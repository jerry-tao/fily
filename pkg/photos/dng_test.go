package photos

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/executable"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/stretchr/testify/require"
)

type syntheticTag struct {
	tag   uint16
	typ   uint16
	count uint32
	data  []byte
}

const (
	tiffTypeByte      = 1
	tiffTypeASCII     = 2
	tiffTypeShort     = 3
	tiffTypeLong      = 4
	tiffTypeRational  = 5
	tiffTypeSRational = 10

	tagNewSubfileType     = 0x00FE
	tagImageWidth         = 0x0100
	tagImageLength        = 0x0101
	tagCompression        = 0x0103
	tagMake               = 0x010F
	tagModel              = 0x0110
	tagStripOffsets       = 0x0111
	tagOrientation        = 0x0112
	tagStripByteCounts    = 0x0117
	tagSubIFDs            = 0x014A
	tagExposureTime       = 0x829A
	tagExifIFD            = 0x8769
	tagGPSIFD             = 0x8825
	tagDateTimeOriginal   = 0x9003
	tagOffsetTimeOriginal = 0x9011
	tagPixelXDimension    = 0xA002
	tagPixelYDimension    = 0xA003
	tagLensMake           = 0xA433
	tagLensModel          = 0xA434
	tagDefaultCropSize    = 0xC620

	compressionJPEG   = 7
	compressionJPEGXL = 52546
)

func makeJPEGBytes(t *testing.T, w, h int, c color.Color) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	require.NoError(t, jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}))
	return buf.Bytes()
}

// makeSOF3Strip builds a header starting with JPEG SOI + Lossless SOF3 marker,
// matching what DNG raw sensor strips look like to naive JPEG magic sniffers.
func makeSOF3Strip() []byte {
	return []byte{
		0xFF, 0xD8, // SOI
		0xFF, 0xC3, // SOF3 (Lossless JPEG)
		0x00, 0x0B, // length
		0x0C,       // 12-bit precision
		0x00, 0x10, // height
		0x00, 0x10, // width
		0x01,       // components
		0x01, 0x11, 0x00,
		0xFF, 0xD9,
	}
}

func u16Bytes(order binary.ByteOrder, vals ...uint16) []byte {
	buf := make([]byte, len(vals)*2)
	for i, v := range vals {
		order.PutUint16(buf[i*2:], v)
	}
	return buf
}

func u32Bytes(order binary.ByteOrder, vals ...uint32) []byte {
	buf := make([]byte, len(vals)*4)
	for i, v := range vals {
		order.PutUint32(buf[i*4:], v)
	}
	return buf
}

func ratBytes(order binary.ByteOrder, pairs ...[2]uint32) []byte {
	buf := make([]byte, len(pairs)*8)
	for i, p := range pairs {
		order.PutUint32(buf[i*8:], p[0])
		order.PutUint32(buf[i*8+4:], p[1])
	}
	return buf
}

func asciiBytes(s string) []byte {
	return append([]byte(s), 0)
}

type tiffBuilder struct {
	order binary.ByteOrder
	buf   bytes.Buffer
}

func newTIFFBuilder(order binary.ByteOrder) *tiffBuilder {
	tb := &tiffBuilder{order: order}
	if order == binary.LittleEndian {
		tb.buf.WriteString("II")
	} else {
		tb.buf.WriteString("MM")
	}
	tb.buf.Write(u16Bytes(order, 42))
	tb.buf.Write(u32Bytes(order, 0)) // placeholder for first IFD offset
	return tb
}

func (tb *tiffBuilder) setFirstIFD(offset uint32) {
	b := tb.buf.Bytes()
	tb.order.PutUint32(b[4:8], offset)
}

func (tb *tiffBuilder) appendBlob(data []byte) uint32 {
	if tb.buf.Len()%2 == 1 {
		tb.buf.WriteByte(0)
	}
	off := uint32(tb.buf.Len())
	tb.buf.Write(data)
	return off
}

func (tb *tiffBuilder) writeIFD(tags []syntheticTag, nextOffset uint32) uint32 {
	// Ensure tag entries are sorted ascending as required by TIFF.
	sorted := make([]syntheticTag, len(tags))
	copy(sorted, tags)
	for i := 1; i < len(sorted); i++ {
		for j := i; j > 0 && sorted[j-1].tag > sorted[j].tag; j-- {
			sorted[j-1], sorted[j] = sorted[j], sorted[j-1]
		}
	}

	resolved := make([][4]byte, len(sorted))
	for i, tg := range sorted {
		if len(tg.data) <= 4 {
			copy(resolved[i][:], tg.data)
		} else {
			off := tb.appendBlob(tg.data)
			tb.order.PutUint32(resolved[i][:], off)
		}
	}

	if tb.buf.Len()%2 == 1 {
		tb.buf.WriteByte(0)
	}
	ifdOff := uint32(tb.buf.Len())
	tb.buf.Write(u16Bytes(tb.order, uint16(len(sorted))))
	for i, tg := range sorted {
		tb.buf.Write(u16Bytes(tb.order, tg.tag, tg.typ))
		tb.buf.Write(u32Bytes(tb.order, tg.count))
		tb.buf.Write(resolved[i][:])
	}
	tb.buf.Write(u32Bytes(tb.order, nextOffset))
	return ifdOff
}

func buildTestDNG(t *testing.T, order binary.ByteOrder, primaryCompression uint16, primaryStrip []byte, previewJPEG []byte) []byte {
	t.Helper()
	tb := newTIFFBuilder(order)

	primaryStripOff := tb.appendBlob(primaryStrip)
	previewOff := tb.appendBlob(previewJPEG)

	// SubIFD 1: full-resolution primary raw (with SOF3 or JXL compression)
	rawSubIFD := tb.writeIFD([]syntheticTag{
		{tag: tagNewSubfileType, typ: tiffTypeLong, count: 1, data: u32Bytes(order, 0)},
		{tag: tagImageWidth, typ: tiffTypeLong, count: 1, data: u32Bytes(order, 4032)},
		{tag: tagImageLength, typ: tiffTypeLong, count: 1, data: u32Bytes(order, 3024)},
		{tag: tagCompression, typ: tiffTypeShort, count: 1, data: u16Bytes(order, primaryCompression)},
		{tag: tagStripOffsets, typ: tiffTypeLong, count: 1, data: u32Bytes(order, primaryStripOff)},
		{tag: tagStripByteCounts, typ: tiffTypeLong, count: 1, data: u32Bytes(order, uint32(len(primaryStrip)))},
		{tag: tagDefaultCropSize, typ: tiffTypeLong, count: 2, data: u32Bytes(order, 4000, 3000)},
	}, 0)

	// SubIFD 2: embedded baseline JPEG preview (no EXIF orientation inside JPEG)
	previewSubIFD := tb.writeIFD([]syntheticTag{
		{tag: tagNewSubfileType, typ: tiffTypeLong, count: 1, data: u32Bytes(order, 1)},
		{tag: tagImageWidth, typ: tiffTypeLong, count: 1, data: u32Bytes(order, 640)},
		{tag: tagImageLength, typ: tiffTypeLong, count: 1, data: u32Bytes(order, 480)},
		{tag: tagCompression, typ: tiffTypeShort, count: 1, data: u16Bytes(order, compressionJPEG)},
		{tag: tagStripOffsets, typ: tiffTypeLong, count: 1, data: u32Bytes(order, previewOff)},
		{tag: tagStripByteCounts, typ: tiffTypeLong, count: 1, data: u32Bytes(order, uint32(len(previewJPEG)))},
	}, 0)

	exifIFD := tb.writeIFD([]syntheticTag{
		{tag: tagExposureTime, typ: tiffTypeRational, count: 1, data: ratBytes(order, [2]uint32{1, 100})},
		{tag: tagDateTimeOriginal, typ: tiffTypeASCII, count: uint32(len(asciiBytes("2026:05:01 12:30:45"))), data: asciiBytes("2026:05:01 12:30:45")},
		{tag: tagOffsetTimeOriginal, typ: tiffTypeASCII, count: uint32(len(asciiBytes("+08:00"))), data: asciiBytes("+08:00")},
		{tag: tagPixelXDimension, typ: tiffTypeLong, count: 1, data: u32Bytes(order, 4000)},
		{tag: tagPixelYDimension, typ: tiffTypeLong, count: 1, data: u32Bytes(order, 3000)},
		{tag: tagLensMake, typ: tiffTypeASCII, count: uint32(len(asciiBytes("Apple"))), data: asciiBytes("Apple")},
		{tag: tagLensModel, typ: tiffTypeASCII, count: uint32(len(asciiBytes("Main Camera"))), data: asciiBytes("Main Camera")},
	}, 0)

	gpsIFD := tb.writeIFD([]syntheticTag{
		{tag: 0x0001, typ: tiffTypeASCII, count: 2, data: asciiBytes("N")},
		{tag: 0x0002, typ: tiffTypeRational, count: 3, data: ratBytes(order, [2]uint32{39, 1}, [2]uint32{54, 1}, [2]uint32{0, 1})},
		{tag: 0x0003, typ: tiffTypeASCII, count: 2, data: asciiBytes("E")},
		{tag: 0x0004, typ: tiffTypeRational, count: 3, data: ratBytes(order, [2]uint32{116, 1}, [2]uint32{24, 1}, [2]uint32{0, 1})},
	}, 0)

	ifd0 := tb.writeIFD([]syntheticTag{
		{tag: tagMake, typ: tiffTypeASCII, count: uint32(len(asciiBytes("Apple"))), data: asciiBytes("Apple")},
		{tag: tagModel, typ: tiffTypeASCII, count: uint32(len(asciiBytes("iPhone 16 Pro"))), data: asciiBytes("iPhone 16 Pro")},
		{tag: tagOrientation, typ: tiffTypeShort, count: 1, data: u16Bytes(order, 6)},
		{tag: tagSubIFDs, typ: tiffTypeLong, count: 2, data: u32Bytes(order, rawSubIFD, previewSubIFD)},
		{tag: tagExifIFD, typ: tiffTypeLong, count: 1, data: u32Bytes(order, exifIFD)},
		{tag: tagGPSIFD, typ: tiffTypeLong, count: 1, data: u32Bytes(order, gpsIFD)},
	}, 0)
	tb.setFirstIFD(ifd0)
	return tb.buf.Bytes()
}

func TestDNGEmbeddedPreviewAndExif(t *testing.T) {
	preview := makeJPEGBytes(t, 640, 480, color.RGBA{R: 30, G: 120, B: 200, A: 255})
	jxl := []byte{0xFF, 0x0A, 0x00, 0x00}
	cases := []struct {
		name        string
		order       binary.ByteOrder
		compression uint16
		strip       []byte
	}{
		{"little-endian lossless-jpeg-raw", binary.LittleEndian, compressionJPEG, makeSOF3Strip()},
		{"big-endian dng1.7-proraw-jxl", binary.BigEndian, compressionJPEGXL, jxl},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := buildTestDNG(t, tc.order, tc.compression, tc.strip, preview)
			path := filepath.Join(t.TempDir(), "IMG_0001.DNG")
			require.NoError(t, os.WriteFile(path, data, 0o600))

			info, err := BasicImageInfo(path)
			require.NoError(t, err)
			require.Equal(t, BasicInfo{Width: 4000, Height: 3000}, info)

			exif := readDNGExif(path)
			require.Equal(t, "Apple", exif.Make)
			require.Equal(t, "iPhone 16 Pro", exif.Model)
			require.Equal(t, "Main Camera", exif.LensModel)
			require.EqualValues(t, 6, exif.Orientation)
			require.EqualValues(t, 1, exif.ExposureTime.Numerator)
			require.EqualValues(t, 100, exif.ExposureTime.Denominator)
			require.Equal(t, "Beijing", exif.Location.City)
			wantTime, err := time.Parse("2006:01:02 15:04:05-07:00", "2026:05:01 12:30:45+08:00")
			require.NoError(t, err)
			require.True(t, exif.Time.Equal(wantTime))

			// Orientation=6 rotates landscape 640x480 embedded JPEG into portrait.
			sized, err := JPEGPreview(path, 320)
			require.NoError(t, err)
			cfg, err := jpeg.DecodeConfig(bytes.NewReader(sized))
			require.NoError(t, err)
			require.Equal(t, 240, cfg.Width)
			require.Equal(t, 320, cfg.Height)

			full, err := JPEGPreview(path, 0)
			require.NoError(t, err)
			cfg, err = jpeg.DecodeConfig(bytes.NewReader(full))
			require.NoError(t, err)
			require.Equal(t, 480, cfg.Width)
			require.Equal(t, 640, cfg.Height)

			sim, err := similarityThumbnail(path)
			require.NoError(t, err)
			simCfg, err := png.DecodeConfig(bytes.NewReader(sim))
			require.NoError(t, err)
			require.LessOrEqual(t, simCfg.Width, similarityPreviewSize)
			require.LessOrEqual(t, simCfg.Height, similarityPreviewSize)
		})
	}
}

func TestDNGScanBucketIntegration(t *testing.T) {
	database, err := db.Initialize(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })

	bucket := &db.Bucket{Name: "raw", Location: t.TempDir()}
	bucket.MarkerID, err = fs.BindBucketMarker(bucket.Location, "")
	require.NoError(t, err)
	require.NoError(t, database.CreateBucket(bucket))

	preview := makeJPEGBytes(t, 320, 240, color.RGBA{R: 180, G: 80, B: 40, A: 255})
	dng := buildTestDNG(t, binary.LittleEndian, compressionJPEGXL, []byte{0xFF, 0x0A, 0x01, 0x02}, preview)
	require.NoError(t, os.WriteFile(filepath.Join(bucket.Location, "ProRAW.DNG"), dng, 0o600))
	require.NoError(t, fs.NewFS(database).IndexBucket(bucket.Name))

	initPhotoSettings(t)
	service := NewService(database)
	service.buckets = []int{bucket.ID}
	require.NoError(t, service.ScanAll())

	items, total, err := service.ListPhotos(bucket.ID, 0, "", nil, db.PhotoTypeAll, 0, 0)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, items, 1)
	require.Equal(t, "iPhone 16 Pro", items[0].Model)
	require.Equal(t, "Beijing", items[0].City)
	require.Equal(t, 4000, items[0].Width)
	require.Equal(t, 3000, items[0].Height)

	thumb, err := service.Preview(items[0].ID, "thumbnail")
	require.NoError(t, err)
	defer thumb.Close()
	cfg, err := jpeg.DecodeConfig(thumb)
	require.NoError(t, err)
	require.Equal(t, 240, cfg.Width)
	require.Equal(t, 320, cfg.Height)
}

func TestDNGFallbackWithoutEmbeddedPreview(t *testing.T) {
	// DNG with no embedded preview should fall back to dcraw_emu when available.
	tb := newTIFFBuilder(binary.LittleEndian)
	ifd0 := tb.writeIFD([]syntheticTag{
		{tag: tagImageWidth, typ: tiffTypeLong, count: 1, data: u32Bytes(binary.LittleEndian, 100)},
		{tag: tagImageLength, typ: tiffTypeLong, count: 1, data: u32Bytes(binary.LittleEndian, 80)},
		{tag: tagCompression, typ: tiffTypeShort, count: 1, data: u16Bytes(binary.LittleEndian, compressionJPEGXL)},
	}, 0)
	tb.setFirstIFD(ifd0)
	dngPath := filepath.Join(t.TempDir(), "nopreview.dng")
	require.NoError(t, os.WriteFile(dngPath, tb.buf.Bytes(), 0o600))

	if runtime.GOOS != "windows" {
		// Fake dcraw_emu script that writes a valid TIFF and records its flags.
		tiffPath := filepath.Join(t.TempDir(), "decoded.tiff")
		img := image.NewRGBA(image.Rect(0, 0, 100, 80))
		var tiffBuf bytes.Buffer
		// Use PNG->vips or write a tiny uncompressed TIFF directly.
		_ = img
		_ = tiffBuf
		// Let's write a valid uncompressed 2x2 RGB TIFF directly in Go.
		rawTIFF := buildUncompressedRGBTIFF(40, 30)
		argsLog := filepath.Join(t.TempDir(), "args.txt")
		script := filepath.Join(t.TempDir(), "dcraw_emu")
		tiffFixture := filepath.Join(t.TempDir(), "fixture.tiff")
		require.NoError(t, os.WriteFile(tiffFixture, rawTIFF, 0o600))
		_ = tiffPath
		scriptBody := "#!/bin/sh\n" +
			"printf '%s\\n' \"$*\" >> " + argsLog + "\n" +
			"dest=''\nprev=''\n" +
			"for a in \"$@\"; do\n" +
			"  if [ \"$prev\" = \"-Z\" ]; then dest=\"$a\"; fi\n" +
			"  prev=\"$a\"\n" +
			"done\n" +
			"cp " + tiffFixture + " \"$dest\"\n"
		require.NoError(t, os.WriteFile(script, []byte(scriptBody), 0o700))
		t.Setenv("DCRAW_EMU_PATH", script)

		info, err := BasicImageInfo(dngPath)
		require.NoError(t, err)
		require.Equal(t, BasicInfo{Width: 100, Height: 80}, info)

		thumb, err := JPEGPreview(dngPath, 320)
		require.NoError(t, err)
		_, err = jpeg.Decode(bytes.NewReader(thumb))
		require.NoError(t, err)

		full, err := JPEGPreview(dngPath, 0)
		require.NoError(t, err)
		_, err = jpeg.Decode(bytes.NewReader(full))
		require.NoError(t, err)

		logged, err := os.ReadFile(argsLog)
		require.NoError(t, err)
		lines := bytes.Split(bytes.TrimSpace(logged), []byte("\n"))
		require.Len(t, lines, 2)
		require.Contains(t, string(lines[0]), " -h ")
		require.NotContains(t, string(lines[1]), " -h ")
	}

	// Uncompressed Bayer CFA DNG without embedded preview must NOT fall back to vips
	// when dcraw_emu is missing (vips would render raw 16-bit Bayer as grayscale/white).
	cfaTB := newTIFFBuilder(binary.LittleEndian)
	cfaPixels := make([]byte, 32*32*2)
	cfaStrip := cfaTB.appendBlob(cfaPixels)
	cfaIFD := cfaTB.writeIFD([]syntheticTag{
		{tag: tagNewSubfileType, typ: tiffTypeLong, count: 1, data: u32Bytes(binary.LittleEndian, 0)},
		{tag: tagImageWidth, typ: tiffTypeLong, count: 1, data: u32Bytes(binary.LittleEndian, 32)},
		{tag: tagImageLength, typ: tiffTypeLong, count: 1, data: u32Bytes(binary.LittleEndian, 32)},
		{tag: 0x0102, typ: tiffTypeShort, count: 1, data: u16Bytes(binary.LittleEndian, 16)},
		{tag: tagCompression, typ: tiffTypeShort, count: 1, data: u16Bytes(binary.LittleEndian, 1)},
		{tag: 0x0106, typ: tiffTypeShort, count: 1, data: u16Bytes(binary.LittleEndian, 32803)},
		{tag: tagStripOffsets, typ: tiffTypeLong, count: 1, data: u32Bytes(binary.LittleEndian, cfaStrip)},
		{tag: 0x0115, typ: tiffTypeShort, count: 1, data: u16Bytes(binary.LittleEndian, 1)},
		{tag: 0x0116, typ: tiffTypeLong, count: 1, data: u32Bytes(binary.LittleEndian, 32)},
		{tag: tagStripByteCounts, typ: tiffTypeLong, count: 1, data: u32Bytes(binary.LittleEndian, uint32(len(cfaPixels)))},
	}, 0)
	cfaTB.setFirstIFD(cfaIFD)
	cfaPath := filepath.Join(t.TempDir(), "raw_cfa.dng")
	require.NoError(t, os.WriteFile(cfaPath, cfaTB.buf.Bytes(), 0o600))
	t.Setenv("DCRAW_EMU_PATH", filepath.Join(t.TempDir(), "missing-dcraw"))
	_, err := JPEGPreview(cfaPath, 320)
	require.Error(t, err)
	_, err = JPEGPreview(cfaPath, 0)
	require.Error(t, err)

	// Corrupt / truncated DNG must return an error cleanly without panicking.
	corrupt := filepath.Join(t.TempDir(), "corrupt.dng")
	require.NoError(t, os.WriteFile(corrupt, []byte("II*\x00\xff\xff\xff\x7f"), 0o600))
	_, err = BasicImageInfo(corrupt)
	require.Error(t, err)
	_, err = JPEGPreview(corrupt, 320)
	require.Error(t, err)
}

func TestRealDcrawEmuWhenInstalled(t *testing.T) {
	if executable.Find("dcraw_emu") == "" {
		t.Skip("dcraw_emu not installed")
	}
	// Minimal valid uncompressed 64x64 16-bit RGGB CFA DNG with no embedded preview.
	order := binary.LittleEndian
	tb := newTIFFBuilder(order)
	const w, h = 64, 64
	pixels := make([]byte, w*h*2)
	for i := 0; i < w*h; i++ {
		order.PutUint16(pixels[i*2:], 4096)
	}
	stripOff := tb.appendBlob(pixels)
	cm := make([]byte, 9*8)
	for i, num := range []int32{1000, 0, 0, 0, 1000, 0, 0, 0, 1000} {
		order.PutUint32(cm[i*8:], uint32(num))
		order.PutUint32(cm[i*8+4:], 1000)
	}
	ifd0 := tb.writeIFD([]syntheticTag{
		{tag: tagNewSubfileType, typ: tiffTypeLong, count: 1, data: u32Bytes(order, 0)},
		{tag: tagImageWidth, typ: tiffTypeLong, count: 1, data: u32Bytes(order, w)},
		{tag: tagImageLength, typ: tiffTypeLong, count: 1, data: u32Bytes(order, h)},
		{tag: 0x0102, typ: tiffTypeShort, count: 1, data: u16Bytes(order, 16)},    // BitsPerSample
		{tag: tagCompression, typ: tiffTypeShort, count: 1, data: u16Bytes(order, 1)},
		{tag: 0x0106, typ: tiffTypeShort, count: 1, data: u16Bytes(order, 32803)}, // CFA
		{tag: tagStripOffsets, typ: tiffTypeLong, count: 1, data: u32Bytes(order, stripOff)},
		{tag: 0x0115, typ: tiffTypeShort, count: 1, data: u16Bytes(order, 1)},     // SamplesPerPixel
		{tag: 0x0116, typ: tiffTypeLong, count: 1, data: u32Bytes(order, h)},      // RowsPerStrip
		{tag: tagStripByteCounts, typ: tiffTypeLong, count: 1, data: u32Bytes(order, uint32(len(pixels)))},
		{tag: 0x828D, typ: tiffTypeShort, count: 2, data: u16Bytes(order, 2, 2)},  // CFARepeatPatternDim
		{tag: 0x828E, typ: tiffTypeByte, count: 4, data: []byte{0, 1, 1, 2}},      // CFAPattern RGGB
		{tag: 0xC612, typ: tiffTypeByte, count: 4, data: []byte{1, 4, 0, 0}},      // DNGVersion
		{tag: 0xC613, typ: tiffTypeByte, count: 4, data: []byte{1, 1, 0, 0}},      // DNGBackwardVersion
		{tag: 0xC614, typ: tiffTypeASCII, count: 5, data: asciiBytes("Fily")},     // UniqueCameraModel
		{tag: 0xC621, typ: tiffTypeSRational, count: 9, data: cm},                 // ColorMatrix1
	}, 0)
	tb.setFirstIFD(ifd0)
	path := filepath.Join(t.TempDir(), "cfa.dng")
	require.NoError(t, os.WriteFile(path, tb.buf.Bytes(), 0o600))

	data, err := JPEGPreview(path, 0)
	require.NoError(t, err)
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	require.NoError(t, err)
	require.Equal(t, w, cfg.Width)
	require.Equal(t, h, cfg.Height)
}

func injectJPEGExif(t *testing.T, jpgBytes, exifTIFF []byte) []byte {
	t.Helper()
	require.Greater(t, len(jpgBytes), 2)
	require.Equal(t, []byte{0xFF, 0xD8}, jpgBytes[:2])
	app1Payload := append([]byte("Exif\x00\x00"), exifTIFF...)
	var out bytes.Buffer
	out.Write(jpgBytes[:2])
	out.Write([]byte{0xFF, 0xE1})
	_ = binary.Write(&out, binary.BigEndian, uint16(len(app1Payload)+2))
	out.Write(app1Payload)
	out.Write(jpgBytes[2:])
	return out.Bytes()
}

func buildTestTIFFExifForCamera(t *testing.T, makeName, modelName, lensName string, orient uint16) []byte {
	t.Helper()
	order := binary.LittleEndian
	tb := newTIFFBuilder(order)
	exifIFD := tb.writeIFD([]syntheticTag{
		{tag: tagExposureTime, typ: tiffTypeRational, count: 1, data: ratBytes(order, [2]uint32{1, 250})},
		{tag: tagDateTimeOriginal, typ: tiffTypeASCII, count: uint32(len(asciiBytes("2026:07:01 10:20:30"))), data: asciiBytes("2026:07:01 10:20:30")},
		{tag: tagOffsetTimeOriginal, typ: tiffTypeASCII, count: uint32(len(asciiBytes("+08:00"))), data: asciiBytes("+08:00")},
		{tag: tagLensModel, typ: tiffTypeASCII, count: uint32(len(asciiBytes(lensName))), data: asciiBytes(lensName)},
	}, 0)
	gpsIFD := tb.writeIFD([]syntheticTag{
		{tag: 0x0001, typ: tiffTypeASCII, count: 2, data: asciiBytes("N")},
		{tag: 0x0002, typ: tiffTypeRational, count: 3, data: ratBytes(order, [2]uint32{39, 1}, [2]uint32{54, 1}, [2]uint32{0, 1})},
		{tag: 0x0003, typ: tiffTypeASCII, count: 2, data: asciiBytes("E")},
		{tag: 0x0004, typ: tiffTypeRational, count: 3, data: ratBytes(order, [2]uint32{116, 1}, [2]uint32{24, 1}, [2]uint32{0, 1})},
	}, 0)
	ifd0 := tb.writeIFD([]syntheticTag{
		{tag: tagMake, typ: tiffTypeASCII, count: uint32(len(asciiBytes(makeName))), data: asciiBytes(makeName)},
		{tag: tagModel, typ: tiffTypeASCII, count: uint32(len(asciiBytes(modelName))), data: asciiBytes(modelName)},
		{tag: tagOrientation, typ: tiffTypeShort, count: 1, data: u16Bytes(order, orient)},
		{tag: tagExifIFD, typ: tiffTypeLong, count: 1, data: u32Bytes(order, exifIFD)},
		{tag: tagGPSIFD, typ: tiffTypeLong, count: 1, data: u32Bytes(order, gpsIFD)},
	}, 0)
	tb.setFirstIFD(ifd0)
	return tb.buf.Bytes()
}

func makeISOBMFFBox(kind string, parts ...[]byte) []byte {
	payload := bytes.Join(parts, nil)
	var out bytes.Buffer
	_ = binary.Write(&out, binary.BigEndian, uint32(8+len(payload)))
	out.WriteString(kind)
	out.Write(payload)
	return out.Bytes()
}

func buildTestCR3(t *testing.T, includePRVW bool, preview, thumb []byte) []byte {
	t.Helper()
	order := binary.LittleEndian
	// CMT1: IFD0
	tb1 := newTIFFBuilder(order)
	cmt1IFD := tb1.writeIFD([]syntheticTag{
		{tag: tagImageWidth, typ: tiffTypeLong, count: 1, data: u32Bytes(order, 8192)},
		{tag: tagImageLength, typ: tiffTypeLong, count: 1, data: u32Bytes(order, 5464)},
		{tag: tagMake, typ: tiffTypeASCII, count: uint32(len(asciiBytes("Canon"))), data: asciiBytes("Canon")},
		{tag: tagModel, typ: tiffTypeASCII, count: uint32(len(asciiBytes("EOS R5"))), data: asciiBytes("EOS R5")},
		{tag: tagOrientation, typ: tiffTypeShort, count: 1, data: u16Bytes(order, 6)},
	}, 0)
	tb1.setFirstIFD(cmt1IFD)

	// CMT2: ExifIFD tags directly in root IFD
	tb2 := newTIFFBuilder(order)
	cmt2IFD := tb2.writeIFD([]syntheticTag{
		{tag: tagExposureTime, typ: tiffTypeRational, count: 1, data: ratBytes(order, [2]uint32{1, 250})},
		{tag: tagDateTimeOriginal, typ: tiffTypeASCII, count: uint32(len(asciiBytes("2026:07:01 10:20:30"))), data: asciiBytes("2026:07:01 10:20:30")},
		{tag: tagOffsetTimeOriginal, typ: tiffTypeASCII, count: uint32(len(asciiBytes("+08:00"))), data: asciiBytes("+08:00")},
		{tag: tagPixelXDimension, typ: tiffTypeLong, count: 1, data: u32Bytes(order, 8192)},
		{tag: tagPixelYDimension, typ: tiffTypeLong, count: 1, data: u32Bytes(order, 5464)},
		{tag: tagLensModel, typ: tiffTypeASCII, count: uint32(len(asciiBytes("RF50mm F1.2 L USM"))), data: asciiBytes("RF50mm F1.2 L USM")},
	}, 0)
	tb2.setFirstIFD(cmt2IFD)

	// CMT4: GPSIFD tags directly in root IFD
	tb4 := newTIFFBuilder(order)
	cmt4IFD := tb4.writeIFD([]syntheticTag{
		{tag: 0x0001, typ: tiffTypeASCII, count: 2, data: asciiBytes("N")},
		{tag: 0x0002, typ: tiffTypeRational, count: 3, data: ratBytes(order, [2]uint32{39, 1}, [2]uint32{54, 1}, [2]uint32{0, 1})},
		{tag: 0x0003, typ: tiffTypeASCII, count: 2, data: asciiBytes("E")},
		{tag: 0x0004, typ: tiffTypeRational, count: 3, data: ratBytes(order, [2]uint32{116, 1}, [2]uint32{24, 1}, [2]uint32{0, 1})},
	}, 0)
	tb4.setFirstIFD(cmt4IFD)

	thmbHdr := make([]byte, 16)
	binary.BigEndian.PutUint16(thmbHdr[4:6], 160)
	binary.BigEndian.PutUint16(thmbHdr[6:8], 120)

	canonUUID := []byte("\x85\xc0\xb6\x87\x82\x0f\x11\xe0\x81\x11\xf4\xce\x46\x2b\x6a\x48")
	moovUUID := makeISOBMFFBox("uuid", canonUUID,
		makeISOBMFFBox("CMT1", tb1.buf.Bytes()),
		makeISOBMFFBox("CMT2", tb2.buf.Bytes()),
		makeISOBMFFBox("CMT4", tb4.buf.Bytes()),
		makeISOBMFFBox("THMB", thmbHdr, thumb),
	)
	moov := makeISOBMFFBox("moov", moovUUID)
	ftyp := makeISOBMFFBox("ftyp", []byte("crx \x00\x00\x00\x01crx isom"))

	var parts [][]byte
	parts = append(parts, ftyp, moov)
	if includePRVW {
		prvwUUID := []byte("\xea\xf4\x2b\x5e\x1c\x98\x4b\x88\xb9\xfb\xb7\xdc\x40\x6e\x4d\x16")
		xdata := make([]byte, 32)
		copy(xdata[12:16], "PRVW")
		binary.BigEndian.PutUint16(xdata[22:24], 640)
		binary.BigEndian.PutUint16(xdata[24:26], 480)
		parts = append(parts, makeISOBMFFBox("uuid", prvwUUID, xdata, preview))
	}
	return bytes.Join(parts, nil)
}

func TestCameraRAWFormats(t *testing.T) {
	preview := makeJPEGBytes(t, 640, 480, color.RGBA{R: 40, G: 140, B: 210, A: 255})
	thumb := makeJPEGBytes(t, 160, 120, color.RGBA{R: 200, G: 80, B: 40, A: 255})
	dir := t.TempDir()

	// 1. Canon CR2 (old-style JPEG compression = 6 in IFD0)
	order := binary.LittleEndian
	cr2TB := newTIFFBuilder(order)
	cr2PrevOff := cr2TB.appendBlob(preview)
	cr2Exif := cr2TB.writeIFD([]syntheticTag{
		{tag: tagDateTimeOriginal, typ: tiffTypeASCII, count: uint32(len(asciiBytes("2026:07:01 10:20:30"))), data: asciiBytes("2026:07:01 10:20:30")},
		{tag: tagOffsetTimeOriginal, typ: tiffTypeASCII, count: uint32(len(asciiBytes("+08:00"))), data: asciiBytes("+08:00")},
	}, 0)
	cr2IFD0 := cr2TB.writeIFD([]syntheticTag{
		{tag: tagImageWidth, typ: tiffTypeLong, count: 1, data: u32Bytes(order, 6000)},
		{tag: tagImageLength, typ: tiffTypeLong, count: 1, data: u32Bytes(order, 4000)},
		{tag: tagCompression, typ: tiffTypeShort, count: 1, data: u16Bytes(order, 6)},
		{tag: tagMake, typ: tiffTypeASCII, count: uint32(len(asciiBytes("Canon"))), data: asciiBytes("Canon")},
		{tag: tagModel, typ: tiffTypeASCII, count: uint32(len(asciiBytes("EOS 5D Mark IV"))), data: asciiBytes("EOS 5D Mark IV")},
		{tag: tagStripOffsets, typ: tiffTypeLong, count: 1, data: u32Bytes(order, cr2PrevOff)},
		{tag: tagStripByteCounts, typ: tiffTypeLong, count: 1, data: u32Bytes(order, uint32(len(preview)))},
		{tag: tagExifIFD, typ: tiffTypeLong, count: 1, data: u32Bytes(order, cr2Exif)},
	}, 0)
	cr2TB.setFirstIFD(cr2IFD0)
	cr2Path := filepath.Join(dir, "canon.cr2")
	require.NoError(t, os.WriteFile(cr2Path, cr2TB.buf.Bytes(), 0o600))

	info, err := BasicImageInfo(cr2Path)
	require.NoError(t, err)
	require.Equal(t, BasicInfo{Width: 6000, Height: 4000}, info)
	ex, err := ReadExifFile(cr2Path)
	require.NoError(t, err)
	require.Equal(t, "Canon", ex.Make)
	require.Equal(t, "EOS 5D Mark IV", ex.Model)

	// 2. TIFF-based Sony ARW / Nikon NEF / Pentax PEF / Samsung SRW via JPEGInterchangeFormat
	for _, tc := range []struct{ ext, makeName, modelName string }{
		{".arw", "SONY", "ILCE-7M4"},
		{".nef", "NIKON CORPORATION", "NIKON Z 8"},
		{".pef", "PENTAX", "K-3 III"},
		{".srw", "SAMSUNG", "NX1"},
	} {
		tb := newTIFFBuilder(order)
		pOff := tb.appendBlob(preview)
		subRaw := tb.writeIFD([]syntheticTag{
			{tag: tagNewSubfileType, typ: tiffTypeLong, count: 1, data: u32Bytes(order, 0)},
			{tag: tagImageWidth, typ: tiffTypeLong, count: 1, data: u32Bytes(order, 7000)},
			{tag: tagImageLength, typ: tiffTypeLong, count: 1, data: u32Bytes(order, 4668)},
		}, 0)
		ifd1 := tb.writeIFD([]syntheticTag{
			{tag: 0x0201, typ: tiffTypeLong, count: 1, data: u32Bytes(order, pOff)},
			{tag: 0x0202, typ: tiffTypeLong, count: 1, data: u32Bytes(order, uint32(len(preview)))},
		}, 0)
		ifd0 := tb.writeIFD([]syntheticTag{
			{tag: tagMake, typ: tiffTypeASCII, count: uint32(len(asciiBytes(tc.makeName))), data: asciiBytes(tc.makeName)},
			{tag: tagModel, typ: tiffTypeASCII, count: uint32(len(asciiBytes(tc.modelName))), data: asciiBytes(tc.modelName)},
			{tag: tagSubIFDs, typ: tiffTypeLong, count: 1, data: u32Bytes(order, subRaw)},
		}, ifd1)
		tb.setFirstIFD(ifd0)
		p := filepath.Join(dir, "cam"+tc.ext)
		require.NoError(t, os.WriteFile(p, tb.buf.Bytes(), 0o600))
		gotInfo, err := BasicImageInfo(p)
		require.NoError(t, err, tc.ext)
		require.Equal(t, BasicInfo{Width: 7000, Height: 4668}, gotInfo, tc.ext)
		gotEx, err := ReadExifFile(p)
		require.NoError(t, err, tc.ext)
		require.Equal(t, tc.makeName, gotEx.Make, tc.ext)
		gotJPG, err := JPEGPreview(p, 320)
		require.NoError(t, err, tc.ext)
		_, err = jpeg.DecodeConfig(bytes.NewReader(gotJPG))
		require.NoError(t, err, tc.ext)
	}

	// 3. Panasonic RW2 (magic 0x0055, SensorWidth/Height, JpgFromRaw 0x002E with EXIF fallback)
	rw2Jpg := injectJPEGExif(t, preview, buildTestTIFFExifForCamera(t, "Panasonic", "DC-S5M2", "LUMIX S 50/F1.8", 1))
	rw2TB := newTIFFBuilder(order)
	rw2Off := rw2TB.appendBlob(rw2Jpg)
	rw2IFD := rw2TB.writeIFD([]syntheticTag{
		{tag: 0x0002, typ: tiffTypeLong, count: 1, data: u32Bytes(order, 6000)},
		{tag: 0x0003, typ: tiffTypeLong, count: 1, data: u32Bytes(order, 4000)},
		{tag: 0x002E, typ: 7, count: uint32(len(rw2Jpg)), data: u32Bytes(order, rw2Off)},
	}, 0)
	// Patch raw offset tag 0x002E to point directly at rw2Off (since count > 4 writeIFD writes blob separately otherwise).
	rw2Bytes := rw2TB.buf.Bytes()
	order.PutUint16(rw2Bytes[2:4], 0x0055)
	_ = rw2IFD
	// Rebuild cleanly using writeIFD's automatic blob placement for tag 0x002E:
	rw2TB2 := newTIFFBuilder(order)
	rw2IFD2 := rw2TB2.writeIFD([]syntheticTag{
		{tag: 0x0002, typ: tiffTypeLong, count: 1, data: u32Bytes(order, 6000)},
		{tag: 0x0003, typ: tiffTypeLong, count: 1, data: u32Bytes(order, 4000)},
		{tag: 0x002E, typ: 7, count: uint32(len(rw2Jpg)), data: rw2Jpg},
	}, 0)
	rw2TB2.setFirstIFD(rw2IFD2)
	rw2Data := rw2TB2.buf.Bytes()
	order.PutUint16(rw2Data[2:4], 0x0055)
	rw2Path := filepath.Join(dir, "panasonic.rw2")
	require.NoError(t, os.WriteFile(rw2Path, rw2Data, 0o600))
	rw2Info, err := BasicImageInfo(rw2Path)
	require.NoError(t, err)
	require.Equal(t, BasicInfo{Width: 6000, Height: 4000}, rw2Info)
	rw2Ex, err := ReadExifFile(rw2Path)
	require.NoError(t, err)
	require.Equal(t, "Panasonic", rw2Ex.Make)
	require.Equal(t, "Beijing", rw2Ex.Location.City)

	// 4. Olympus ORF (magic 0x4F52 "RO")
	orfTB := newTIFFBuilder(order)
	orfPrevOff := orfTB.appendBlob(preview)
	orfIFD := orfTB.writeIFD([]syntheticTag{
		{tag: tagImageWidth, typ: tiffTypeLong, count: 1, data: u32Bytes(order, 5184)},
		{tag: tagImageLength, typ: tiffTypeLong, count: 1, data: u32Bytes(order, 3888)},
		{tag: tagMake, typ: tiffTypeASCII, count: uint32(len(asciiBytes("OLYMPUS"))), data: asciiBytes("OLYMPUS")},
		{tag: 0x0201, typ: tiffTypeLong, count: 1, data: u32Bytes(order, orfPrevOff)},
		{tag: 0x0202, typ: tiffTypeLong, count: 1, data: u32Bytes(order, uint32(len(preview)))},
	}, 0)
	orfTB.setFirstIFD(orfIFD)
	orfData := orfTB.buf.Bytes()
	order.PutUint16(orfData[2:4], 0x4F52)
	orfPath := filepath.Join(dir, "olympus.orf")
	require.NoError(t, os.WriteFile(orfPath, orfData, 0o600))
	orfInfo, err := BasicImageInfo(orfPath)
	require.NoError(t, err)
	require.Equal(t, BasicInfo{Width: 5184, Height: 3888}, orfInfo)
	orfEx, err := ReadExifFile(orfPath)
	require.NoError(t, err)
	require.Equal(t, "OLYMPUS", orfEx.Make)

	// 5. Fujifilm RAF
	rafJpg := injectJPEGExif(t, preview, buildTestTIFFExifForCamera(t, "FUJIFILM", "X-T5", "XF35mmF1.4 R", 6))
	var raf bytes.Buffer
	rafHdr := make([]byte, 128)
	copy(rafHdr[:16], "FUJIFILMCCD-RAW ")
	binary.BigEndian.PutUint32(rafHdr[84:88], 128)
	binary.BigEndian.PutUint32(rafHdr[88:92], uint32(len(rafJpg)))
	raf.Write(rafHdr)
	raf.Write(rafJpg)
	rafPath := filepath.Join(dir, "fuji.raf")
	require.NoError(t, os.WriteFile(rafPath, raf.Bytes(), 0o600))
	rafInfo, err := BasicImageInfo(rafPath)
	require.NoError(t, err)
	require.Equal(t, BasicInfo{Width: 640, Height: 480}, rafInfo)
	rafEx, err := ReadExifFile(rafPath)
	require.NoError(t, err)
	require.Equal(t, "FUJIFILM", rafEx.Make)
	require.Equal(t, "X-T5", rafEx.Model)
	require.Equal(t, "Beijing", rafEx.Location.City)
	rafPrev, err := JPEGPreview(rafPath, 0)
	require.NoError(t, err)
	rafCfg, err := jpeg.DecodeConfig(bytes.NewReader(rafPrev))
	require.NoError(t, err)
	require.Equal(t, 480, rafCfg.Width)
	require.Equal(t, 640, rafCfg.Height)

	// 6. Canon CR3 (PRVW preferred over THMB + Orientation=6 + fallback to THMB)
	cr3Full := buildTestCR3(t, true, preview, thumb)
	cr3Path := filepath.Join(dir, "canon.cr3")
	require.NoError(t, os.WriteFile(cr3Path, cr3Full, 0o600))
	cr3Info, err := BasicImageInfo(cr3Path)
	require.NoError(t, err)
	require.Equal(t, BasicInfo{Width: 8192, Height: 5464}, cr3Info)
	cr3Ex, err := ReadExifFile(cr3Path)
	require.NoError(t, err)
	require.Equal(t, "Canon", cr3Ex.Make)
	require.Equal(t, "EOS R5", cr3Ex.Model)
	require.Equal(t, "RF50mm F1.2 L USM", cr3Ex.LensModel)
	require.Equal(t, "Beijing", cr3Ex.Location.City)
	cr3Prev, err := JPEGPreview(cr3Path, 0)
	require.NoError(t, err)
	cr3Cfg, err := jpeg.DecodeConfig(bytes.NewReader(cr3Prev))
	require.NoError(t, err)
	require.Equal(t, 480, cr3Cfg.Width)
	require.Equal(t, 640, cr3Cfg.Height)

	cr3ThumbOnly := buildTestCR3(t, false, nil, thumb)
	cr3ThumbPath := filepath.Join(dir, "canon_thumb.cr3")
	require.NoError(t, os.WriteFile(cr3ThumbPath, cr3ThumbOnly, 0o600))
	cr3ThumbPrev, err := JPEGPreview(cr3ThumbPath, 0)
	require.NoError(t, err)
	cr3ThumbCfg, err := jpeg.DecodeConfig(bytes.NewReader(cr3ThumbPrev))
	require.NoError(t, err)
	require.Equal(t, 120, cr3ThumbCfg.Width)
	require.Equal(t, 160, cr3ThumbCfg.Height)

	// 7. Integration scan of CR3 and RAF in a photo bucket
	database, err := db.Initialize(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })
	bucket := &db.Bucket{Name: "cameras", Location: t.TempDir()}
	bucket.MarkerID, err = fs.BindBucketMarker(bucket.Location, "")
	require.NoError(t, err)
	require.NoError(t, database.CreateBucket(bucket))
	require.NoError(t, os.WriteFile(filepath.Join(bucket.Location, "IMG_0010.CR3"), cr3Full, 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(bucket.Location, "DSCF0010.RAF"), raf.Bytes(), 0o600))
	require.NoError(t, fs.NewFS(database).IndexBucket(bucket.Name))
	initPhotoSettings(t)
	service := NewService(database)
	service.buckets = []int{bucket.ID}
	require.NoError(t, service.ScanAll())
	photos, total, err := service.ListPhotos(bucket.ID, 0, "", nil, db.PhotoTypeAll, 0, 0)
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Len(t, photos, 2)
}

func buildUncompressedRGBTIFF(w, h int) []byte {
	order := binary.LittleEndian
	tb := newTIFFBuilder(order)
	pixels := make([]byte, w*h*3)
	for i := 0; i < len(pixels); i += 3 {
		pixels[i] = 90
		pixels[i+1] = 140
		pixels[i+2] = 210
	}
	stripOff := tb.appendBlob(pixels)
	ifd0 := tb.writeIFD([]syntheticTag{
		{tag: tagImageWidth, typ: tiffTypeLong, count: 1, data: u32Bytes(order, uint32(w))},
		{tag: tagImageLength, typ: tiffTypeLong, count: 1, data: u32Bytes(order, uint32(h))},
		{tag: 0x0102, typ: tiffTypeShort, count: 3, data: u16Bytes(order, 8, 8, 8)},
		{tag: tagCompression, typ: tiffTypeShort, count: 1, data: u16Bytes(order, 1)},
		{tag: 0x0106, typ: tiffTypeShort, count: 1, data: u16Bytes(order, 2)},
		{tag: tagStripOffsets, typ: tiffTypeLong, count: 1, data: u32Bytes(order, stripOff)},
		{tag: 0x0115, typ: tiffTypeShort, count: 1, data: u16Bytes(order, 3)},
		{tag: 0x0116, typ: tiffTypeLong, count: 1, data: u32Bytes(order, uint32(h))},
		{tag: tagStripByteCounts, typ: tiffTypeLong, count: 1, data: u32Bytes(order, uint32(len(pixels)))},
	}, 0)
	tb.setFirstIFD(ifd0)
	return tb.buf.Bytes()
}

func TestExtendedExifFields(t *testing.T) {
	order := binary.LittleEndian

	// 1. DNG with EXIF tags placed directly in IFD0 (no ExifIFD), matching Insta360 Ace Pro.
	tb := newTIFFBuilder(order)
	ifd0 := tb.writeIFD([]syntheticTag{
		{tag: tagMake, typ: tiffTypeASCII, count: 14, data: asciiBytes("Arashi Vision")},
		{tag: tagModel, typ: tiffTypeASCII, count: 17, data: asciiBytes("Insta360 Ace Pro")},
		{tag: 0x0132, typ: tiffTypeASCII, count: 20, data: asciiBytes("2023:12:27 22:28:15")},
		{tag: tagExposureTime, typ: tiffTypeRational, count: 1, data: ratBytes(order, [2]uint32{85898055, 4294967295})},
		{tag: 0x829D, typ: tiffTypeRational, count: 1, data: ratBytes(order, [2]uint32{4294967295, 1651910558})}, // FNumber 2.6
		{tag: 0x8822, typ: tiffTypeShort, count: 1, data: u16Bytes(order, 2)},                                   // ExposureProgram Normal
		{tag: 0x8827, typ: tiffTypeShort, count: 1, data: u16Bytes(order, 1009)},                                // ISO
		{tag: 0x920A, typ: tiffTypeRational, count: 1, data: ratBytes(order, [2]uint32{4294967295, 976128909})}, // FocalLength 4.4
		{tag: 0xA405, typ: tiffTypeShort, count: 1, data: u16Bytes(order, 16)},                                  // FocalLengthIn35mmFilm
	}, 0)
	tb.setFirstIFD(ifd0)
	dngPath := filepath.Join(t.TempDir(), "insta360.dng")
	require.NoError(t, os.WriteFile(dngPath, tb.buf.Bytes(), 0o600))

	got := readDNGExif(dngPath)
	require.Equal(t, "Arashi Vision", got.Make)
	require.Equal(t, "Insta360 Ace Pro", got.Model)
	require.EqualValues(t, 1, got.ExposureTime.Numerator)
	require.EqualValues(t, 50, got.ExposureTime.Denominator)
	require.Equal(t, "Normal", got.ExposureProgram)
	require.InDelta(t, 2.6, got.FNumber, 0.01)
	require.EqualValues(t, 1009, got.ISO)
	require.InDelta(t, 4.4, got.FocalLength, 0.01)
	require.EqualValues(t, 16, got.FocalLength35mm)

	// 2. Standard JPEG with EXIF in ExifIFD.
	jtb := newTIFFBuilder(order)
	exifIFD := jtb.writeIFD([]syntheticTag{
		{tag: tagExposureTime, typ: tiffTypeRational, count: 1, data: ratBytes(order, [2]uint32{10, 1000})},
		{tag: 0x829D, typ: tiffTypeRational, count: 1, data: ratBytes(order, [2]uint32{18, 10})},
		{tag: 0x8822, typ: tiffTypeShort, count: 1, data: u16Bytes(order, 3)},
		{tag: 0x8827, typ: tiffTypeShort, count: 1, data: u16Bytes(order, 400)},
		{tag: 0x920A, typ: tiffTypeRational, count: 1, data: ratBytes(order, [2]uint32{50, 1})},
		{tag: 0xA405, typ: tiffTypeShort, count: 1, data: u16Bytes(order, 50)},
	}, 0)
	jIFD0 := jtb.writeIFD([]syntheticTag{
		{tag: tagMake, typ: tiffTypeASCII, count: 5, data: asciiBytes("Sony")},
		{tag: tagExifIFD, typ: tiffTypeLong, count: 1, data: u32Bytes(order, exifIFD)},
	}, 0)
	jtb.setFirstIFD(jIFD0)
	jpgBytes := injectJPEGExif(t, makeJPEGBytes(t, 16, 16, color.RGBA{R: 10, G: 20, B: 30, A: 255}), jtb.buf.Bytes())
	jpgPath := filepath.Join(t.TempDir(), "photo.jpg")
	require.NoError(t, os.WriteFile(jpgPath, jpgBytes, 0o600))

	jpgExif, err := ReadExifFile(jpgPath)
	require.NoError(t, err)
	require.Equal(t, "Sony", jpgExif.Make)
	require.EqualValues(t, 1, jpgExif.ExposureTime.Numerator)
	require.EqualValues(t, 100, jpgExif.ExposureTime.Denominator)
	require.Equal(t, "Aperture priority", jpgExif.ExposureProgram)
	require.InDelta(t, 1.8, jpgExif.FNumber, 0.01)
	require.EqualValues(t, 400, jpgExif.ISO)
	require.InDelta(t, 50.0, jpgExif.FocalLength, 0.01)
	require.EqualValues(t, 50, jpgExif.FocalLength35mm)
}
