//go:build faceopencv

package face

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBundledModelsInstallAndRepair(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "models", "face")
	if err := InstallModels(ctx, dir); err != nil {
		t.Fatal(err)
	}
	for _, a := range assets {
		if !a.matches(filepath.Join(dir, a.name)) {
			t.Fatalf("missing or corrupt bundled file %s", a.name)
		}
	}

	// A previous installation may have valid weights next to a damaged model.
	recognizer := filepath.Join(dir, RecognizerFile)
	stamp := time.Unix(1200000000, 0)
	if err := os.Chtimes(recognizer, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	detector := filepath.Join(dir, DetectorFile)
	data, err := os.ReadFile(detector)
	if err != nil {
		t.Fatal(err)
	}
	data[0] ^= 0xff
	if err := os.WriteFile(detector, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := InstallModels(ctx, dir); err != nil {
		t.Fatal(err)
	}
	for _, a := range assets {
		if !a.matches(filepath.Join(dir, a.name)) {
			t.Fatalf("repair failed for %s", a.name)
		}
	}
	info, err := os.Stat(recognizer)
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().Equal(stamp) {
		t.Fatal("valid recognition model was rewritten")
	}
}

func TestInvalidBundleCannotOverwriteCachedModel(t *testing.T) {
	dir := t.TempDir()
	cached := filepath.Join(dir, DetectorFile)
	if err := os.WriteFile(cached, []byte("existing model"), 0600); err != nil {
		t.Fatal(err)
	}
	a := modelAsset{name: DetectorFile, sha256: "invalid digest"}
	if err := a.install(dir); err == nil {
		t.Fatal("published model with incorrect hash")
	}
	data, err := os.ReadFile(cached)
	if err != nil || string(data) != "existing model" {
		t.Fatalf("cached file was modified: %q, %v", data, err)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 {
		t.Fatalf("unexpected files after failed install: %v, %v", files, err)
	}
}
