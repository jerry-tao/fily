package photos

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/jerry-tao/fily/internal/dng"
	"github.com/jerry-tao/fily/pkg/executable"
)

func deinit() {}

func vipsFileSimilarityThumbnail(path string) ([]byte, error) {
	return executable.Command("vips", "thumbnail", path, ".png[strip]", strconv.Itoa(similarityPreviewSize)).Output()
}

func vipsBufferSimilarityThumbnail(data []byte, orientation uint32) ([]byte, error) {
	dir, err := os.MkdirTemp("", "fily-vips-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	src := filepath.Join(dir, "input.img")
	if err := os.WriteFile(src, data, 0o600); err != nil {
		return nil, err
	}
	if orientation > 1 && !dng.HasExifOrientation(data) {
		thumb := filepath.Join(dir, "thumb.png")
		if out, err := executable.Command("vips", "thumbnail", src, thumb, strconv.Itoa(similarityPreviewSize)).CombinedOutput(); err != nil {
			return nil, wrapVipsError(err, out)
		}
		oriented := filepath.Join(dir, "oriented.png")
		if err := applyWindowsVipsOrientation(thumb, oriented, orientation); err != nil {
			return nil, err
		}
		return executable.Command("vips", "copy", oriented, ".png[strip]").Output()
	}
	return vipsFileSimilarityThumbnail(src)
}

func similarityThumbnail(path string) ([]byte, error) {
	if dng.IsPath(path) {
		return dngSimilarityThumbnail(path)
	}
	return vipsFileSimilarityThumbnail(path)
}

func thumbnailTo(src string, dst string, size int) error {
	if dng.IsPath(src) {
		data, err := dngJPEGPreview(src, size)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, data, 0o666)
	}
	if size == 0 {
		return liveTo(src, dst)
	}
	cmd := executable.Command("vipsthumbnail", "-s", strconv.Itoa(size), src, "-o", dst+"[optimize_coding,keep=none]")
	return cmd.Run()
}

func vipsFileJPEGPreview(path string, size int) ([]byte, error) {
	if size == 0 {
		return live(path)
	}
	cmd := executable.Command("vips", "thumbnail", path, ".jpg[optimize_coding,keep=none]", strconv.Itoa(size))
	return cmd.Output()
}

func vipsBufferJPEGPreview(data []byte, size int, orientation uint32) ([]byte, error) {
	dir, err := os.MkdirTemp("", "fily-vips-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	src := filepath.Join(dir, "input.img")
	if err := os.WriteFile(src, data, 0o600); err != nil {
		return nil, err
	}
	hasExifOrient := dng.HasExifOrientation(data)
	if size > 0 {
		if orientation > 1 && !hasExifOrient {
			thumb := filepath.Join(dir, "thumb.v")
			if out, err := executable.Command("vips", "thumbnail", src, thumb, strconv.Itoa(size)).CombinedOutput(); err != nil {
				return nil, wrapVipsError(err, out)
			}
			oriented := filepath.Join(dir, "oriented.v")
			if err := applyWindowsVipsOrientation(thumb, oriented, orientation); err != nil {
				return nil, err
			}
			return executable.Command("vips", "copy", oriented, ".jpg[optimize_coding,keep=none]").Output()
		}
		return vipsFileJPEGPreview(src, size)
	}
	if hasExifOrient {
		oriented := filepath.Join(dir, "oriented.v")
		if out, err := executable.Command("vips", "autorot", src, oriented).CombinedOutput(); err != nil {
			return nil, wrapVipsError(err, out)
		}
		return live(oriented)
	}
	if orientation > 1 {
		oriented := filepath.Join(dir, "oriented.v")
		if err := applyWindowsVipsOrientation(src, oriented, orientation); err != nil {
			return nil, err
		}
		return live(oriented)
	}
	return live(src)
}

func JPEGPreview(path string, size int) ([]byte, error) {
	if dng.IsPath(path) {
		return dngJPEGPreview(path, size)
	}
	return vipsFileJPEGPreview(path, size)
}

func liveTo(src, dst string) error {
	cmd := executable.Command("vips", "jpegsave", src, dst)
	return cmd.Run()
}

func live(path string) ([]byte, error) {
	cmd := executable.Command("vips", "copy", path, ".jpg")
	return cmd.Output()
}

func vipsFileBasicImageInfo(path string) (BasicInfo, error) {
	dimension := func(field string) (int, error) {
		data, err := executable.Command("vipsheader", "-f", field, path).Output()
		if err != nil {
			return 0, err
		}
		return strconv.Atoi(strings.TrimSpace(string(data)))
	}
	width, err := dimension("width")
	if err != nil {
		return BasicInfo{}, err
	}
	height, err := dimension("height")
	if err != nil {
		return BasicInfo{}, err
	}
	return BasicInfo{Width: width, Height: height}, nil
}

func vipsExifBlob(string) []byte { return nil }

func BasicImageInfo(path string) (BasicInfo, error) {
	if dng.IsPath(path) {
		return dngBasicImageInfo(path)
	}
	return vipsFileBasicImageInfo(path)
}

func applyWindowsVipsOrientation(src, dst string, orientation uint32) error {
	flipThenRotate := func(dir, angle string) error {
		tmp := src + ".flip.v"
		if out, err := executable.Command("vips", "flip", src, tmp, dir).CombinedOutput(); err != nil {
			return wrapVipsError(err, out)
		}
		if out, err := executable.Command("vips", "rot", tmp, dst, angle).CombinedOutput(); err != nil {
			return wrapVipsError(err, out)
		}
		return nil
	}
	switch orientation {
	case 2:
		if out, err := executable.Command("vips", "flip", src, dst, "horizontal").CombinedOutput(); err != nil {
			return wrapVipsError(err, out)
		}
	case 3:
		if out, err := executable.Command("vips", "rot", src, dst, "d180").CombinedOutput(); err != nil {
			return wrapVipsError(err, out)
		}
	case 4:
		if out, err := executable.Command("vips", "flip", src, dst, "vertical").CombinedOutput(); err != nil {
			return wrapVipsError(err, out)
		}
	case 5:
		return flipThenRotate("horizontal", "d270")
	case 6:
		if out, err := executable.Command("vips", "rot", src, dst, "d90").CombinedOutput(); err != nil {
			return wrapVipsError(err, out)
		}
	case 7:
		return flipThenRotate("horizontal", "d90")
	case 8:
		if out, err := executable.Command("vips", "rot", src, dst, "d270").CombinedOutput(); err != nil {
			return wrapVipsError(err, out)
		}
	default:
		if out, err := executable.Command("vips", "copy", src, dst).CombinedOutput(); err != nil {
			return wrapVipsError(err, out)
		}
	}
	return nil
}

func wrapVipsError(err error, out []byte) error {
	msg := strings.TrimSpace(string(out))
	if msg == "" {
		return err
	}
	return os.NewSyscallError(msg, err)
}
