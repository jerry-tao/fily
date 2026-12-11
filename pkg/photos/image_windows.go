package photos

import (
	"os/exec"
	"strconv"
	"strings"

	"github.com/jerry-tao/fily/pkg/executable"
)

func init() {
	executable.Register("vips")
}

func deinit() {}

func similarityThumbnail(path string) ([]byte, error) {
	return exec.Command("vips.exe", "thumbnail", path, ".png[strip]", strconv.Itoa(similarityPreviewSize)).Output()
}

// TODO on windows, the destination file is relative to the source file path.
func thumbnailTo(src string, dst string, size int) error {
	if size == 0 {
		return liveTo(src, dst)
	}
	cmd := exec.Command("vipsthumbnail.exe", "-s", strconv.Itoa(size), src, "-o", dst+"[optimize_coding,keep=none]")
	return cmd.Run()
}

func JPEGPreview(path string, size int) ([]byte, error) {
	if size == 0 {
		return live(path)
	}
	cmd := exec.Command("vips.exe", "thumbnail", path, ".jpg[optimize_coding,keep=none]", strconv.Itoa(size))
	return cmd.Output()
}

func liveTo(src, dst string) error {
	cmd := exec.Command("vips.exe", "jpegsave", src, dst)
	return cmd.Run()
}

func live(path string) ([]byte, error) {
	cmd := exec.Command("vips.exe", "copy", path, ".jpg")
	return cmd.Output()
}

func BasicImageInfo(path string) (BasicInfo, error) {
	widthCmd := exec.Command("vipsheader.exe", "-f", "width", path)
	width, err := widthCmd.Output()
	if err != nil {
		return BasicInfo{}, err
	}
	height, err := exec.Command("vipsheader.exe", "-f", "height", path).Output()
	if err != nil {
		return BasicInfo{}, err
	}
	ws := strings.Trim(string(width), "\r\n")
	ws = strings.Trim(ws, "\n")
	w, err := strconv.Atoi(ws)
	if err != nil {
		return BasicInfo{}, err
	}
	hs := strings.Trim(string(height), "\r\n")
	hs = strings.Trim(hs, "\n")
	h, err := strconv.Atoi(hs)
	if err != nil {
		return BasicInfo{}, err
	}
	return BasicInfo{
		Width:  w,
		Height: h,
	}, nil
}
