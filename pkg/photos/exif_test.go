package photos

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jerry-tao/fily/internal/testmedia"
	"github.com/stretchr/testify/require"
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

func buildTestTIFFExifBlob(t *testing.T) []byte {
	t.Helper()
	order := binary.LittleEndian
	tb := newTIFFBuilder(order)
	exifIFD := tb.writeIFD([]syntheticTag{
		{tag: tagDateTimeOriginal, typ: tiffTypeASCII, count: uint32(len(asciiBytes("2026:06:15 08:09:10"))), data: asciiBytes("2026:06:15 08:09:10")},
		{tag: tagOffsetTimeOriginal, typ: tiffTypeASCII, count: uint32(len(asciiBytes("+08:00"))), data: asciiBytes("+08:00")},
	}, 0)
	gpsIFD := tb.writeIFD([]syntheticTag{
		{tag: 0x0001, typ: tiffTypeASCII, count: 2, data: asciiBytes("N")},
		{tag: 0x0002, typ: tiffTypeRational, count: 3, data: ratBytes(order, [2]uint32{39, 1}, [2]uint32{54, 1}, [2]uint32{0, 1})},
		{tag: 0x0003, typ: tiffTypeASCII, count: 2, data: asciiBytes("E")},
		{tag: 0x0004, typ: tiffTypeRational, count: 3, data: ratBytes(order, [2]uint32{116, 1}, [2]uint32{24, 1}, [2]uint32{0, 1})},
	}, 0)
	ifd0 := tb.writeIFD([]syntheticTag{
		{tag: tagMake, typ: tiffTypeASCII, count: uint32(len(asciiBytes("FilyCam"))), data: asciiBytes("FilyCam")},
		{tag: tagModel, typ: tiffTypeASCII, count: uint32(len(asciiBytes("Stream1"))), data: asciiBytes("Stream1")},
		{tag: 0x0132, typ: tiffTypeASCII, count: uint32(len(asciiBytes("2026:06:15 08:09:10"))), data: asciiBytes("2026:06:15 08:09:10")},
		{tag: tagExifIFD, typ: tiffTypeLong, count: 1, data: u32Bytes(order, exifIFD)},
		{tag: tagGPSIFD, typ: tiffTypeLong, count: 1, data: u32Bytes(order, gpsIFD)},
		{tag: 0x9010, typ: tiffTypeASCII, count: uint32(len(asciiBytes("+08:00"))), data: asciiBytes("+08:00")},
	}, 0)
	tb.setFirstIFD(ifd0)
	return tb.buf.Bytes()
}

func TestReadExifFileStreaming(t *testing.T) {
	exifBlob := buildTestTIFFExifBlob(t)
	bigPayload := make([]byte, 4<<20)
	wantTime, err := time.Parse("2006:01:02 15:04:05-07:00", "2026:06:15 08:09:10+08:00")
	require.NoError(t, err)

	dir := t.TempDir()

	// 1. JPEG: APP0 + APP1(Exif) + SOS + 4 MiB image scan payload
	var jpg bytes.Buffer
	jpg.Write([]byte{0xFF, 0xD8})
	jpg.Write([]byte{0xFF, 0xE0, 0x00, 0x08, 'J', 'F', 'I', 'F', 0x00, 0x01})
	app1 := append([]byte("Exif\x00\x00"), exifBlob...)
	jpg.Write([]byte{0xFF, 0xE1})
	_ = binary.Write(&jpg, binary.BigEndian, uint16(len(app1)+2))
	jpg.Write(app1)
	jpg.Write([]byte{0xFF, 0xDA, 0x00, 0x04, 0x01, 0x00})
	jpg.Write(bigPayload)
	jpg.Write([]byte{0xFF, 0xD9})
	jpgPath := filepath.Join(dir, "big.jpg")
	require.NoError(t, os.WriteFile(jpgPath, jpg.Bytes(), 0o600))

	// 2. PNG: 4 MiB IDAT followed by eXIf chunk
	var pngBuf bytes.Buffer
	writePNGChunk := func(kind string, data []byte) {
		_ = binary.Write(&pngBuf, binary.BigEndian, uint32(len(data)))
		pngBuf.WriteString(kind)
		pngBuf.Write(data)
		h := crc32.NewIEEE()
		h.Write([]byte(kind))
		h.Write(data)
		_ = binary.Write(&pngBuf, binary.BigEndian, h.Sum32())
	}
	pngBuf.WriteString("\x89PNG\r\n\x1a\n")
	writePNGChunk("IDAT", bigPayload)
	writePNGChunk("eXIf", exifBlob)
	writePNGChunk("IEND", nil)
	pngPath := filepath.Join(dir, "big.png")
	require.NoError(t, os.WriteFile(pngPath, pngBuf.Bytes(), 0o600))

	// 3. WebP: 4 MiB VP8 chunk followed by EXIF chunk
	var webp bytes.Buffer
	vp8Len := uint32(len(bigPayload))
	totalRIFF := uint32(4 + 8 + vp8Len + 8 + uint32(len(exifBlob)) + uint32(len(exifBlob)&1))
	webp.WriteString("RIFF")
	_ = binary.Write(&webp, binary.LittleEndian, totalRIFF)
	webp.WriteString("WEBP")
	webp.WriteString("VP8 ")
	_ = binary.Write(&webp, binary.LittleEndian, vp8Len)
	webp.Write(bigPayload)
	webp.WriteString("EXIF")
	_ = binary.Write(&webp, binary.LittleEndian, uint32(len(exifBlob)))
	webp.Write(exifBlob)
	if len(exifBlob)%2 == 1 {
		webp.WriteByte(0)
	}
	webpPath := filepath.Join(dir, "big.webp")
	require.NoError(t, os.WriteFile(webpPath, webp.Bytes(), 0o600))

	// 4. TIFF: parsed directly via io.ReadSeeker
	tiffPath := filepath.Join(dir, "photo.tiff")
	require.NoError(t, os.WriteFile(tiffPath, exifBlob, 0o600))

	for _, p := range []string{jpgPath, pngPath, webpPath, tiffPath} {
		got, err := ReadExifFile(p)
		require.NoError(t, err, p)
		require.Equal(t, "FilyCam", got.Make, p)
		require.Equal(t, "Stream1", got.Model, p)
		require.Equal(t, "Beijing", got.Location.City, p)
		require.True(t, got.Time.Equal(wantTime), p)
	}

	// 5. HEIC fixture
	heicPath := filepath.Join(testmedia.Photos(t), "test.heic")
	heicExif, err := ReadExifFile(heicPath)
	require.NoError(t, err)
	require.Equal(t, "Fily", heicExif.Make)
}
