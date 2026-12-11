//go:build faceopencv

package face

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

//go:embed models/face_detection_yunet_2023mar.onnx models/face_recognition_sface_2021dec.onnx models/LICENSE-yunet models/LICENSE-sface
var bundledModels embed.FS

type modelAsset struct {
	name   string
	sha256 string
}

var assets = []modelAsset{
	{DetectorFile, "8f2383e4dd3cfbb4553ea8718107fc0423210dc964f9f4280604804ed2552fa4"},
	{RecognizerFile, "0ba9fbfa01b5270c96627c4ef784da859931e02f04419c829e83484087c34e79"},
	{"LICENSE-yunet", "c83b8120c50ccbd4c4f96edf53141bdd566ebb8f8e9227e415326aa1b1aba958"},
	{"LICENSE-sface", "cfc7749b96f63bd31c3c42b5c471bf756814053e847c10f3eb003417bc523d30"},
}

// InstallModels materializes the bundled files for OpenCV's path-based constructors.
func InstallModels(ctx context.Context, dir string) error {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	for _, a := range assets {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := a.install(dir); err != nil {
			return fmt.Errorf("准备内置文件 %s 失败: %w", a.name, err)
		}
	}
	return nil
}

func (a modelAsset) matches(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, f)
	return err == nil && hex.EncodeToString(h.Sum(nil)) == a.sha256
}

func (a modelAsset) install(dir string) error {
	path := filepath.Join(dir, a.name)
	if a.matches(path) {
		return nil
	}
	src, err := bundledModels.Open("models/" + a.name)
	if err != nil {
		return err
	}
	defer src.Close()

	tmp, err := os.CreateTemp(dir, ".face-model-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	h := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(tmp, h), src)
	closeErr := tmp.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if hex.EncodeToString(h.Sum(nil)) != a.sha256 {
		return fmt.Errorf("内置文件 SHA-256 校验失败")
	}
	if err := os.Rename(tmp.Name(), path); err != nil && !a.matches(path) {
		return err
	}
	return nil
}
