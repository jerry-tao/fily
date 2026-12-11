package photos

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jerry-tao/fily/internal/testmedia"
)

func TestReadExif(t *testing.T) {
	path := filepath.Join(testmedia.Photos(t), "test.heic")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read file: %v", err)
	}
	raw := ReadExif(data)
	if raw.Make != "Fily" || raw.GPSInfo != nil {
		t.Fatalf("unexpected EXIF make %q or GPS data", raw.Make)
	}
}

func TestReadExif2(t *testing.T) {
	lat, lon := 39.90, 116.40
	city, err := readCity(lat, lon)
	if err != nil {
		t.Fatalf("readCity: %v", err)
	}
	if city.City != "Beijing" {
		t.Fatalf("should be Beijing, got %s", city.City)
	}
}
