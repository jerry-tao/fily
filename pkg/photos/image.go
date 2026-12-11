//go:build !windows

package photos

import (
	"os"
	"sync"

	"github.com/davidbyttow/govips/v2/vips"
)

// The desktop launcher sets VIPSHOME to its bundled codecs before the first image.
var startVips = sync.OnceFunc(func() { vips.Startup(nil) })

func deinit() {
	defer vips.Shutdown()
}

func similarityThumbnail(path string) ([]byte, error) {
	startVips()
	ref, err := vips.NewThumbnailFromFile(path, similarityPreviewSize, similarityPreviewSize, vips.InterestingNone)
	if err != nil {
		return nil, err
	}
	defer ref.Close()
	data, _, err := ref.ExportPng(&vips.PngExportParams{StripMetadata: true})
	return data, err
}

func BasicImageInfo(path string) (BasicInfo, error) {
	startVips()
	image, err := vips.NewImageFromFile(path)
	if err != nil {
		return BasicInfo{}, err
	}

	return BasicInfo{
		Width:  image.Width(),
		Height: image.Height(),
	}, nil
}

// govips does not support windows, so we using vips cmd for it.
// JPEGPreview returns a JPEG fitting within size pixels on each side, or full size for zero.
func JPEGPreview(path string, size int) ([]byte, error) {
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

func thumbnailTo(src string, dst string, size int) error {
	data, err := JPEGPreview(src, size)
	if err != nil {
		return err
	}
	dstFile, err := os.Create(dst)
	if err != nil {
		return err
	}

	defer dstFile.Close()
	_, err = dstFile.Write(data)
	if err != nil {
		return err
	}

	return nil
}
