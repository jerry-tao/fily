// Package testmedia builds temporary media for Go tests and desktop verification.
package testmedia

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
)

const width, height = 320, 240

// Encode once per test binary.
var samples = sync.OnceValues(func() (map[string][]byte, error) {
	return Generate("ffmpeg")
})

// Photos creates an isolated temporary directory with a HEIC, a PNG and a
// Live Photo pair. Tests need ffmpeg with libx265 and AAC on PATH.
func Photos(t testing.TB) string {
	t.Helper()
	files, err := samples()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// Generate uses only a test pattern and a synthesized tone, with no input files.
func Generate(ffmpeg string) (map[string][]byte, error) {
	dir, err := os.MkdirTemp("", "fily-media-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	pattern := fmt.Sprintf("testsrc2=size=%dx%d:rate=10:duration=1", width, height)
	const x265 = "pools=none:frame-threads=1:log-level=error:info=0"
	cmd := exec.Command(ffmpeg, "-nostdin", "-v", "error",
		"-f", "lavfi", "-i", pattern, "-f", "lavfi", "-i", "sine=frequency=440:duration=1",
		"-map", "0:v", "-map", "1:a", "-c:v", "libx265", "-preset", "ultrafast",
		"-x265-params", x265, "-tag:v", "hvc1", "-c:a", "aac", "live.mov",
		"-map", "0:v", "-frames:v", "1", "-c:v", "libx265", "-preset", "ultrafast",
		"-x265-params", x265+":keyint=1", "-tag:v", "hvc1", "still.mov",
		"-map", "0:v", "-frames:v", "1", "-threads:v", "1", "-update", "1", "test.png")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("generate HEVC samples: %w: %s", err, out)
	}
	read := func(name string) ([]byte, error) { return os.ReadFile(filepath.Join(dir, name)) }
	still, err := read("still.mov")
	if err != nil {
		return nil, err
	}
	image, err := heic(still)
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{"test.heic": image, "live.heic": image}
	for _, name := range []string{"test.png", "live.mov"} {
		files[name], err = read(name)
		if err != nil {
			return nil, err
		}
	}
	return files, nil
}

// HEIF and MOV use the same HEVC configuration and length-prefixed samples.
// Only read boxes from our own single-frame, video-only MOV.
func movBox(movie []byte, kind string) ([]byte, error) {
	i := bytes.Index(movie, []byte(kind))
	if i >= 4 {
		size := int(binary.BigEndian.Uint32(movie[i-4:]))
		if size >= 8 && size <= len(movie)-(i-4) {
			return movie[i+4 : i-4+size], nil
		}
	}
	return nil, fmt.Errorf("missing %s in generated still", kind)
}

func heic(movie []byte) ([]byte, error) {
	config, err := movBox(movie, "hvcC")
	if err != nil {
		return nil, err
	}
	frame, err := movBox(movie, "mdat")
	if err != nil {
		return nil, err
	}

	// One big-endian TIFF IFD with only the Make tag (ASCII, five bytes).
	exif := join(u32(0), []byte("MM"), u16(42), u32(8), u16(1, 0x010f, 2), u32(5, 26, 0), []byte("Fily\x00"))
	ftyp := box("ftyp", []byte("heic"), u32(0), []byte("mif1heic"))
	offset := len(ftyp) + 8
	entry := func(id int, kind string) []byte {
		return box("infe", u32(2<<24), u16(id, 0), []byte(kind+"\x00"))
	}
	// Item 1 is the primary image. Item 2 describes it with synthetic EXIF.
	meta := box("meta", u32(0),
		box("hdlr", u32(0, 0), []byte("pict"), u32(0, 0, 0), []byte{0}),
		box("pitm", u32(0), u16(1)),
		box("iloc", u32(0), u16(0x4400, 2, 1, 0, 1), u32(offset, len(frame)),
			u16(2, 0, 1), u32(offset+len(frame), len(exif))),
		box("iinf", u32(0), u16(2), entry(1, "hvc1"), entry(2, "Exif")),
		box("iref", u32(0), box("cdsc", u16(2, 1, 1))),
		box("iprp", box("ipco", box("hvcC", config), box("ispe", u32(0, width, height))),
			box("ipma", u32(0, 1), u16(1), []byte{2, 0x81, 2})))
	return join(ftyp, box("mdat", frame, exif), meta), nil
}

func box(kind string, parts ...[]byte) []byte {
	payload := join(parts...)
	return join(u32(8+len(payload)), []byte(kind), payload)
}

func join(parts ...[]byte) []byte { return bytes.Join(parts, nil) }

func u16(values ...int) []byte {
	var buf []byte
	for _, n := range values {
		buf = binary.BigEndian.AppendUint16(buf, uint16(n))
	}
	return buf
}

func u32(values ...int) []byte {
	var buf []byte
	for _, n := range values {
		buf = binary.BigEndian.AppendUint32(buf, uint32(n))
	}
	return buf
}
