package photos

import (
	"bytes"
	"image"
	"image/png"
	"maps"
	"slices"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/log"
	"golang.org/x/image/draw"
)

const (
	similarityPreviewSize = 128
	gridSize              = 16
	pixelBytes            = gridSize * gridSize * 4
	// RMS difference on a 0–255 channel scale. The signature stores the
	// oriented thumbnail dimensions followed by a grid of premultiplied RGBA.
	maxChannelRMS = 10
	maxImageError = pixelBytes * maxChannelRMS * maxChannelRMS
)

func fingerprint(path string) ([]byte, error) {
	data, err := similarityThumbnail(path)
	if err != nil {
		return nil, err
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	grid := image.NewRGBA(image.Rect(0, 0, gridSize, gridSize))
	draw.BiLinear.Scale(grid, grid.Bounds(), img, img.Bounds(), draw.Src, nil)
	return append([]byte{byte(img.Bounds().Dx()), byte(img.Bounds().Dy())}, grid.Pix...), nil
}

func imageError(a, b []byte) int {
	// Allow a little rounding or trimming, while distinguishing different crops.
	x, y := int(a[0])*int(b[1]), int(a[1])*int(b[0])
	if 100*max(x, y) > 105*min(x, y) {
		return maxImageError + 1
	}
	sum := 0
	for i := 2; i < len(a); i++ {
		delta := int(a[i]) - int(b[i])
		sum += delta * delta
		if sum > maxImageError {
			break
		}
	}
	return sum
}

type imageGroup struct {
	reference []byte
	files     []db.SimilarImage
}

type imageMatcher struct {
	groups  []imageGroup
	byColor map[[3]int][]int
}

// If two grids pass the RMS check, their mean in any one of the four
// channels differs by at most 2*maxChannelRMS. Search adjacent color bins
// for candidates, then verify the spatial layout and aspect ratio.
func meanColorBin(signature []byte) [3]int {
	var sum [3]int
	for i := 2; i < len(signature); i += 4 {
		for c := range sum {
			sum[c] += int(signature[i+c])
		}
	}
	for c := range sum {
		sum[c] /= gridSize * gridSize * 2 * maxChannelRMS
	}
	return sum
}

func (m *imageMatcher) add(signature []byte, file db.SimilarImage) {
	// Compare each member directly with the group's first image so that a
	// sequence of small edits cannot chain unrelated endpoints together.
	bin := meanColorBin(signature)
	best, bestError := -1, maxImageError+1
	for r := bin[0] - 1; r <= bin[0]+1; r++ {
		for g := bin[1] - 1; g <= bin[1]+1; g++ {
			for b := bin[2] - 1; b <= bin[2]+1; b++ {
				for _, i := range m.byColor[[3]int{r, g, b}] {
					if diff := imageError(signature, m.groups[i].reference); diff < bestError {
						best, bestError = i, diff
					}
				}
			}
		}
	}
	if best == -1 {
		best = len(m.groups)
		m.groups = append(m.groups, imageGroup{reference: signature})
		m.byColor[bin] = append(m.byColor[bin], best)
	}
	m.groups[best].files = append(m.groups[best].files, file)
}

func scanImage(bucket *db.Bucket, candidate *db.ImageCandidate) ([]byte, error) {
	path, info, err := fs.IndexedRegularPath(bucket, &candidate.File)
	if err != nil {
		return nil, err
	}
	if len(candidate.Signature) == 2+pixelBytes {
		return candidate.Signature, nil
	}
	f, err := fs.OpenFileVersion(path, info)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	signature, err := fingerprint(path)
	if err != nil {
		return nil, err
	}
	return signature, fs.CheckFileVersion(path, info)
}

func ScanSimilarImages(database db.Database) error {
	buckets, err := db.ListBucketConfigsLookup(database)
	if err != nil {
		return err
	}
	byID := make(map[int]*db.Bucket, len(buckets))
	for _, b := range buckets {
		byID[b.ID] = b
	}
	store := database.Duplicates()
	candidates, err := store.ImageCandidates(slices.Sorted(maps.Keys(supportedExtensions)))
	if err != nil {
		return err
	}
	matcher := imageMatcher{byColor: make(map[[3]int][]int)}
	var checked, skipped int
	for i := range candidates {
		c := &candidates[i]
		if isGeneratedPreview(c.Name) {
			continue
		}
		b := byID[c.BucketID]
		signature, err := scanImage(b, c)
		if err != nil {
			skipped++
			log.Warnf("compare image in bucket %d %s: %v", c.BucketID, c.Path, err)
			continue
		}
		if len(c.Signature) != len(signature) {
			saved, err := store.SaveImageFingerprint(&c.File, signature)
			if err != nil {
				return err
			}
			if !saved {
				skipped++
				continue
			}
		}
		matcher.add(signature, db.SimilarImage{ID: c.ID, BucketID: b.ID, Bucket: b.Name, Path: c.Path})
		checked++
	}
	var groups [][]db.SimilarImage
	for _, group := range matcher.groups {
		if len(group.files) > 1 {
			groups = append(groups, group.files)
		}
	}
	return store.PublishSimilarImages(groups, checked, skipped)
}
