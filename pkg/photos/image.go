//go:build !windows

package photos

import (
	"os"
	"sync"

	"github.com/davidbyttow/govips/v2/vips"
	"github.com/jerry-tao/fily/internal/dng"
)

// The desktop launcher sets VIPSHOME to its bundled codecs before the first image.
var startVips = sync.OnceFunc(func() { vips.Startup(nil) })

func deinit() {
	vips.Shutdown()
}

func applyVipsOrientation(image *vips.ImageRef, orientation uint32) error {
	switch orientation {
	case 2:
		return image.Flip(vips.DirectionHorizontal)
	case 3:
		return image.Rotate(vips.Angle180)
	case 4:
		return image.Flip(vips.DirectionVertical)
	case 5:
		if err := image.Flip(vips.DirectionHorizontal); err != nil {
			return err
		}
		return image.Rotate(vips.Angle270)
	case 6:
		return image.Rotate(vips.Angle90)
	case 7:
		if err := image.Flip(vips.DirectionHorizontal); err != nil {
			return err
		}
		return image.Rotate(vips.Angle90)
	case 8:
		return image.Rotate(vips.Angle270)
	default:
		return nil
	}
}

func vipsFileSimilarityThumbnail(path string) ([]byte, error) {
	startVips()
	ref, err := vips.NewThumbnailFromFile(path, similarityPreviewSize, similarityPreviewSize, vips.InterestingNone)
	if err != nil {
		return nil, err
	}
	defer ref.Close()
	data, _, err := ref.ExportPng(&vips.PngExportParams{StripMetadata: true})
	return data, err
}

func vipsBufferSimilarityThumbnail(data []byte, orientation uint32) ([]byte, error) {
	startVips()
	ref, err := vips.NewThumbnailFromBuffer(data, similarityPreviewSize, similarityPreviewSize, vips.InterestingNone)
	if err != nil {
		return nil, err
	}
	defer ref.Close()
	if orientation > 1 && !dng.HasExifOrientation(data) {
		if err := applyVipsOrientation(ref, orientation); err != nil {
			return nil, err
		}
	}
	out, _, err := ref.ExportPng(&vips.PngExportParams{StripMetadata: true})
	return out, err
}

func similarityThumbnail(path string) ([]byte, error) {
	if dng.IsPath(path) {
		return dngSimilarityThumbnail(path)
	}
	return vipsFileSimilarityThumbnail(path)
}

func vipsFileBasicImageInfo(path string) (BasicInfo, error) {
	startVips()
	image, err := vips.NewImageFromFile(path)
	if err != nil {
		return BasicInfo{}, err
	}

	defer image.Close()
	return BasicInfo{
		Width:  image.Width(),
		Height: image.Height(),
	}, nil
}

func vipsExifBlob(path string) []byte {
	startVips()
	image, err := vips.NewImageFromFile(path)
	if err != nil {
		return nil
	}
	defer image.Close()
	return image.GetBlob("exif-data")
}

func BasicImageInfo(path string) (BasicInfo, error) {
	if dng.IsPath(path) {
		return dngBasicImageInfo(path)
	}
	return vipsFileBasicImageInfo(path)
}

func vipsFileJPEGPreview(path string, size int) ([]byte, error) {
	startVips()
	var image *vips.ImageRef
	var err error
	if size > 0 {
		image, err = vips.NewThumbnailFromFile(path, size, size, vips.InterestingNone)
	} else {
		image, err = vips.NewImageFromFile(path)
	}
	if err != nil {
		return nil, err
	}
	defer image.Close()
	b, _, err := image.ExportJpeg(nil)
	if err != nil {
		return nil, err
	}

	return b, nil
}

func vipsBufferJPEGPreview(data []byte, size int, orientation uint32) ([]byte, error) {
	startVips()
	var image *vips.ImageRef
	var err error
	if size > 0 {
		image, err = vips.NewThumbnailFromBuffer(data, size, size, vips.InterestingNone)
		if err != nil {
			return nil, err
		}
		defer image.Close()
		if orientation > 1 && !dng.HasExifOrientation(data) {
			if err := applyVipsOrientation(image, orientation); err != nil {
				return nil, err
			}
			_ = image.RemoveOrientation()
		}
	} else {
		image, err = vips.NewImageFromBuffer(data)
		if err != nil {
			return nil, err
		}
		defer image.Close()
		if image.GetOrientation() > 1 {
			if err := image.AutoRotate(); err != nil {
				return nil, err
			}
		} else if orientation > 1 {
			if err := applyVipsOrientation(image, orientation); err != nil {
				return nil, err
			}
			_ = image.RemoveOrientation()
		}
	}
	b, _, err := image.ExportJpeg(nil)
	if err != nil {
		return nil, err
	}
	return b, nil
}

// JPEGPreview returns a JPEG fitting within size pixels on each side, or full size for zero.
func JPEGPreview(path string, size int) ([]byte, error) {
	if dng.IsPath(path) {
		return dngJPEGPreview(path, size)
	}
	return vipsFileJPEGPreview(path, size)
}

func thumbnailTo(src string, dst string, size int) error {
	data, err := JPEGPreview(src, size)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0o666)
}
