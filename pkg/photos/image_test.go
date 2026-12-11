package photos

import (
	"bytes"
	"github.com/stretchr/testify/assert"
	"image/jpeg"
	"path/filepath"
	"testing"

	"github.com/jerry-tao/fily/internal/testmedia"
)

func TestService_Thumbnail(t *testing.T) {
	o, err := JPEGPreview(filepath.Join(testmedia.Photos(t), "test.heic"), 320)
	if err != nil {
		if len(o) != 0 {
			t.Fatalf("thumbnailCmd: %v", o)
		}
		t.Fatalf("thumbnailCmd: %v", err)

	}
	_, err = jpeg.Decode(bytes.NewBuffer(o))
	if err != nil {
		t.Fatalf("jpeg.Decode: %v", err)
	}
}

func TestService_ThumbnailTo(t *testing.T) {
	target := filepath.Join(t.TempDir(), "test.jpg")
	source := filepath.Join(testmedia.Photos(t), "test.heic")
	assert.NoError(t, thumbnailTo(source, target, 320))
	assert.FileExists(t, target)
}
