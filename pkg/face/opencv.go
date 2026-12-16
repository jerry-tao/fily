//go:build faceopencv

package face

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"slices"

	"github.com/jerry-tao/fily/internal/dng"
	"github.com/jerry-tao/fily/pkg/executable"
	"github.com/zeebo/xxh3"
	"gocv.io/x/gocv"
)

const Available = true

type engine struct {
	detector   gocv.FaceDetectorYN
	recognizer gocv.FaceRecognizerSF
}

func newEngine(dir string) (Engine, error) {
	gocv.SetNumThreads(2)
	return &engine{gocv.NewFaceDetectorYNWithParams(filepath.Join(dir, DetectorFile), "", image.Pt(320, 320), 0.85, 0.3, 5000, int(gocv.NetBackendOpenCV), int(gocv.NetTargetCPU)), gocv.NewFaceRecognizerSF(filepath.Join(dir, RecognizerFile), "")}, nil
}
func (e *engine) Close() { e.detector.Close(); e.recognizer.Close() }

func decode(req Request) (gocv.Mat, error) {
	raw, err := os.ReadFile(req.Path)
	if err != nil {
		return gocv.Mat{}, err
	}
	// Fily indexes complete files using xxh3. Validate the bytes actually decoded.
	if len(req.Checksum) > 0 && !bytes.Equal(req.Checksum, binary.BigEndian.AppendUint64(nil, xxh3.Hash(raw))) {
		return gocv.Mat{}, errors.New("照片内容已改变，等待重新索引")
	}
	img, err := gocv.IMDecode(raw, gocv.IMReadColor)
	if err == nil && !img.Empty() {
		return img, nil
	}
	if img.Ptr() != nil {
		img.Close()
	}
	// HEIC and other formats outside OpenCV's codecs use Fily's libvips installation.
	// Autorotate once before stripping EXIF so coordinates always follow display orientation.
	dir, err := os.MkdirTemp("", "fily-face-")
	if err != nil {
		return gocv.Mat{}, err
	}
	defer os.RemoveAll(dir)
	source := filepath.Join(dir, "input"+filepath.Ext(req.Path))
	target := filepath.Join(dir, "oriented.jpg")
	if err = os.WriteFile(source, raw, 0600); err != nil {
		return gocv.Mat{}, err
	}
	if dng.IsPath(req.Path) {
		if img, ok := decodeDNG(dir, source); ok {
			return img, nil
		}
	}
	if msg, err := executable.Command("vips", "autorot", source, target+"[strip]").CombinedOutput(); err != nil {
		return gocv.Mat{}, fmt.Errorf("解码失败: %w %s", err, msg)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return gocv.Mat{}, err
	}
	return gocv.IMDecode(data, gocv.IMReadColor)
}

func decodeDNG(dir, source string) (gocv.Mat, bool) {
	tryVips := func(input string, orientation uint32) (gocv.Mat, bool) {
		target := filepath.Join(dir, "dng-oriented.jpg")
		var cmdErr error
		if orientation > 1 {
			step := filepath.Join(dir, "dng-autorot.v")
			if err := executable.Command("vips", "autorot", input, step).Run(); err != nil {
				return gocv.Mat{}, false
			}
			cmdErr = applyFaceOrientation(step, target+"[strip]", orientation)
		} else {
			cmdErr = executable.Command("vips", "autorot", input, target+"[strip]").Run()
		}
		if cmdErr != nil {
			return gocv.Mat{}, false
		}
		data, err := os.ReadFile(target)
		if err != nil {
			return gocv.Mat{}, false
		}
		img, err := gocv.IMDecode(data, gocv.IMReadColor)
		if err != nil || img.Empty() {
			if img.Ptr() != nil {
				img.Close()
			}
			return gocv.Mat{}, false
		}
		return img, true
	}

	if insp, err := dng.Inspect(source); err == nil {
		for _, preview := range []*dng.Preview{insp.JPEGPreview, insp.JXLPreview} {
			if preview == nil {
				continue
			}
			previewPath := filepath.Join(dir, "preview.img")
			if err := os.WriteFile(previewPath, preview.Data, 0o600); err != nil {
				continue
			}
			orient := preview.Orientation
			if dng.HasExifOrientation(preview.Data) {
				orient = 1
			}
			if img, ok := tryVips(previewPath, orient); ok {
				return img, true
			}
		}
	}
	if tiffPath, cleanup, err := dng.DcrawToTempTIFF(source, false); err == nil {
		defer cleanup()
		if img, ok := tryVips(tiffPath, 1); ok {
			return img, true
		}
	}
	return gocv.Mat{}, false
}

func applyFaceOrientation(src, dst string, orientation uint32) error {
	flipThenRotate := func(dir, angle string) error {
		tmp := src + ".flip.v"
		if err := executable.Command("vips", "flip", src, tmp, dir).Run(); err != nil {
			return err
		}
		return executable.Command("vips", "rot", tmp, dst, angle).Run()
	}
	switch orientation {
	case 2:
		return executable.Command("vips", "flip", src, dst, "horizontal").Run()
	case 3:
		return executable.Command("vips", "rot", src, dst, "d180").Run()
	case 4:
		return executable.Command("vips", "flip", src, dst, "vertical").Run()
	case 5:
		return flipThenRotate("horizontal", "d270")
	case 6:
		return executable.Command("vips", "rot", src, dst, "d90").Run()
	case 7:
		return flipThenRotate("horizontal", "d90")
	case 8:
		return executable.Command("vips", "rot", src, dst, "d270").Run()
	default:
		return executable.Command("vips", "copy", src, dst).Run()
	}
}

func (e *engine) Detect(req Request) ([]Detection, error) {
	img, err := decode(req)
	if err != nil {
		return nil, err
	}
	defer img.Close()
	if img.Empty() {
		return nil, errors.New("无法解码图片")
	}
	w, h := img.Cols(), img.Rows()
	scale := math.Min(1, 1280/float64(max(w, h)))
	size := image.Pt(max(1, int(math.Round(float64(w)*scale))), max(1, int(math.Round(float64(h)*scale))))
	small := gocv.NewMat()
	defer small.Close()
	gocv.Resize(img, &small, size, 0, 0, gocv.InterpolationArea)
	e.detector.SetInputSize(size)
	boxes := gocv.NewMat()
	defer boxes.Close()
	e.detector.Detect(small, &boxes)
	var result []Detection
	for i := 0; i < boxes.Rows(); i++ {
		row := boxes.Row(i)
		for col := 0; col < 14; col++ {
			ratio := float32(w) / float32(size.X)
			if col%2 == 1 {
				ratio = float32(h) / float32(size.Y)
			}
			row.SetFloatAt(0, col, row.GetFloatAt(0, col)*ratio)
		}
		sample, err := e.extract(img, row)
		row.Close()
		if err != nil {
			return nil, err
		}
		if sample.Right > sample.Left && sample.Bottom > sample.Top {
			result = append(result, sample)
		}
	}
	return result, nil
}

func (e *engine) extract(img, row gocv.Mat) (Detection, error) {
	x, y := row.GetFloatAt(0, 0), row.GetFloatAt(0, 1)
	d := Detection{Left: max(0, int(x)), Top: max(0, int(y)), Right: min(img.Cols(), int(math.Ceil(float64(x+row.GetFloatAt(0, 2))))), Bottom: min(img.Rows(), int(math.Ceil(float64(y+row.GetFloatAt(0, 3))))), Score: row.GetFloatAt(0, 14)}
	d.Turn = faceTurn(row.GetFloatAt(0, 4), row.GetFloatAt(0, 5), row.GetFloatAt(0, 6), row.GetFloatAt(0, 7), row.GetFloatAt(0, 8), row.GetFloatAt(0, 9))
	if d.Right <= d.Left || d.Bottom <= d.Top {
		return d, nil
	}
	aligned, feature := gocv.NewMat(), gocv.NewMat()
	defer aligned.Close()
	defer feature.Close()
	e.recognizer.AlignCrop(img, row, &aligned)
	e.recognizer.Feature(aligned, &feature)
	values, err := feature.DataPtrFloat32()
	if err != nil {
		return d, err
	}
	if len(values) != 128 {
		return d, errors.New("意外的人脸向量维度")
	}
	d.Vector = slices.Clone(values)
	thumb, err := gocv.IMEncode(gocv.JPEGFileExt, aligned)
	if err != nil {
		return d, err
	}
	defer thumb.Close()
	d.Thumbnail = slices.Clone(thumb.GetBytes())
	return d, nil
}
