package photos

import (
	"strconv"
	"strings"

	"github.com/jerry-tao/fily/pkg/executable"
)

func deinit() {}

func similarityThumbnail(path string) ([]byte, error) {
	return executable.Command("vips", "thumbnail", path, ".png[strip]", strconv.Itoa(similarityPreviewSize)).Output()
}

func thumbnailTo(src string, dst string, size int) error {
	if size == 0 {
		return liveTo(src, dst)
	}
	cmd := executable.Command("vipsthumbnail", "-s", strconv.Itoa(size), src, "-o", dst+"[optimize_coding,keep=none]")
	return cmd.Run()
}

func JPEGPreview(path string, size int) ([]byte, error) {
	if size == 0 {
		return live(path)
	}
	cmd := executable.Command("vips", "thumbnail", path, ".jpg[optimize_coding,keep=none]", strconv.Itoa(size))
	return cmd.Output()
}

func liveTo(src, dst string) error {
	cmd := executable.Command("vips", "jpegsave", src, dst)
	return cmd.Run()
}

func live(path string) ([]byte, error) {
	cmd := executable.Command("vips", "copy", path, ".jpg")
	return cmd.Output()
}

func BasicImageInfo(path string) (BasicInfo, error) {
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
