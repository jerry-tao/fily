// Package dng reads camera RAW / DNG metadata, embedded previews, and invokes dcraw_emu fallback.
package dng

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/dsoprea/go-exif/v3"
	exifcommon "github.com/dsoprea/go-exif/v3/common"
	"github.com/jerry-tao/fily/pkg/executable"
)

// Extensions lists all supported camera RAW and DNG file extensions (lowercase).
var Extensions = []string{
	".dng",
	".arw",
	".cr2",
	".cr3",
	".nef",
	".nrw",
	".raf",
	".rw2",
	".orf",
	".pef",
	".srw",
}

const (
	maxIFDs         = 64
	maxIFDEntries   = 4096
	maxPreviewBytes = 64 << 20
	maxCR3Boxes     = 256
	maxCMTBoxBytes  = 1 << 20

	tiffMagicStandard  = 42
	tiffMagicRW2       = 0x0055
	tiffMagicORFRO     = 0x4F52
	tiffMagicORFRS     = 0x5352
	rafMagic           = "FUJIFILMCCD-RAW "
	cr3UUIDCanon       = "\x85\xc0\xb6\x87\x82\x0f\x11\xe0\x81\x11\xf4\xce\x46\x2b\x6a\x48"
	cr3UUIDCanonPrev   = "\xea\xf4\x2b\x5e\x1c\x98\x4b\x88\xb9\xfb\xb7\xdc\x40\x6e\x4d\x16"

	tiffTypeByte      = 1
	tiffTypeASCII     = 2
	tiffTypeShort     = 3
	tiffTypeLong      = 4
	tiffTypeRational  = 5
	tiffTypeSByte     = 6
	tiffTypeUndefined = 7
	tiffTypeSShort    = 8
	tiffTypeSLong     = 9
	tiffTypeSRational = 10
	tiffTypeFloat     = 11
	tiffTypeDouble    = 12
	tiffTypeIFD       = 13

	tagRW2SensorWidth          = 0x0002
	tagRW2SensorHeight         = 0x0003
	tagRW2JpgFromRaw           = 0x002E
	tagNewSubfileType          = 0x00FE
	tagImageWidth                = 0x0100
	tagImageLength               = 0x0101
	tagCompression               = 0x0103
	tagPhotometricInterpretation = 0x0106
	tagMake                      = 0x010F
	tagModel                   = 0x0110
	tagStripOffsets            = 0x0111
	tagOrientation             = 0x0112
	tagStripByteCounts         = 0x0117
	tagDateTime                = 0x0132
	tagSubIFDs                 = 0x014A
	tagJPEGInterchangeFormat   = 0x0201
	tagJPEGInterchangeFormatLn = 0x0202
	tagExposureTime            = 0x829A
	tagFNumber                 = 0x829D
	tagExifIFD                 = 0x8769
	tagExposureProgram         = 0x8822
	tagGPSIFD                  = 0x8825
	tagISOSpeedRatings         = 0x8827
	tagDateTimeOriginal        = 0x9003
	tagOffsetTime              = 0x9010
	tagOffsetTimeOriginal      = 0x9011
	tagFocalLength             = 0x920A
	tagPixelXDimension         = 0xA002
	tagPixelYDimension         = 0xA003
	tagFocalLengthIn35mmFilm   = 0xA405
	tagLensMake                = 0xA433
	tagLensModel               = 0xA434
	tagDefaultCropSize         = 0xC620

	compressionOldJPEG = 6
	compressionJPEG    = 7
	compressionJPEGXL  = 52546

	photometricCFA       = 32803
	photometricLinearRaw = 34892
)

// Preview holds an embedded preview bitstream extracted from a RAW container.
type Preview struct {
	Data        []byte
	Width       int
	Height      int
	Orientation uint32
}

// Inspection describes primary dimensions and embedded previews found in a RAW file.
type Inspection struct {
	Width           int
	Height          int
	IFD0Orientation uint32
	IsRawCFA        bool
	JPEGPreview     *Preview
	JXLPreview      *Preview
}

// GPS holds parsed coordinates from a RAW GPS IFD.
type GPS struct {
	Has          bool
	LatitudeRef  byte
	LongitudeRef byte
	LatitudeDMS  [3]exifcommon.Rational
	LongitudeDMS [3]exifcommon.Rational
	Latitude     float64
	Longitude    float64
	Altitude     int
}

// Metadata holds EXIF fields read from a RAW file's headers.
type Metadata struct {
	Make            string
	Model           string
	LensMake        string
	LensModel       string
	PixelXDimension uint32
	PixelYDimension uint32
	Orientation     uint32
	ExposureTime    exifcommon.Rational
	ExposureProgram string
	FNumber         float64
	ISO             uint32
	FocalLength     float64
	FocalLength35mm uint32
	Time            time.Time
	GPS             GPS
}

// IsPath reports whether path has a supported RAW / DNG extension.
func IsPath(path string) bool {
	return slices.Contains(Extensions, strings.ToLower(filepath.Ext(path)))
}

type rawContainer uint8

const (
	containerUnknown rawContainer = iota
	containerTIFF
	containerRAF
	containerCR3
)

func detectContainer(r io.ReadSeeker) (rawContainer, int64, error) {
	size, err := r.Seek(0, io.SeekEnd)
	if err != nil {
		return containerUnknown, 0, err
	}
	if size < 8 {
		return containerUnknown, size, errors.New("raw header too short")
	}
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return containerUnknown, size, err
	}
	var head [16]byte
	n, err := io.ReadFull(r, head[:min(int(size), len(head))])
	if err != nil {
		return containerUnknown, size, err
	}
	if n >= len(rafMagic) && string(head[:len(rafMagic)]) == rafMagic {
		return containerRAF, size, nil
	}
	if n >= 12 && string(head[4:8]) == "ftyp" && isCR3Header(r, size) {
		return containerCR3, size, nil
	}
	if (head[0] == 'I' && head[1] == 'I') || (head[0] == 'M' && head[1] == 'M') {
		return containerTIFF, size, nil
	}
	return containerUnknown, size, errors.New("unrecognized RAW container")
}

type tiffReader struct {
	r     io.ReadSeeker
	size  int64
	order binary.ByteOrder
	magic uint16
}

type tiffEntry struct {
	tag   uint16
	typ   uint16
	count uint32
	raw   [4]byte
}

func openTIFFReader(r io.ReadSeeker) (*tiffReader, uint32, error) {
	size, err := r.Seek(0, io.SeekEnd)
	if err != nil {
		return nil, 0, err
	}
	if size < 8 {
		return nil, 0, errors.New("tiff header too short")
	}
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return nil, 0, err
	}
	var hdr [8]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, 0, err
	}
	var order binary.ByteOrder
	switch string(hdr[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return nil, 0, errors.New("invalid TIFF byte order")
	}
	magic := order.Uint16(hdr[2:4])
	switch magic {
	case tiffMagicStandard, tiffMagicRW2, tiffMagicORFRO, tiffMagicORFRS:
	default:
		return nil, 0, errors.New("invalid TIFF magic")
	}
	firstIFD := order.Uint32(hdr[4:8])
	return &tiffReader{r: r, size: size, order: order, magic: magic}, firstIFD, nil
}

func tiffTypeSize(typ uint16) uint64 {
	switch typ {
	case tiffTypeByte, tiffTypeASCII, tiffTypeSByte, tiffTypeUndefined:
		return 1
	case tiffTypeShort, tiffTypeSShort:
		return 2
	case tiffTypeLong, tiffTypeSLong, tiffTypeFloat, tiffTypeIFD:
		return 4
	case tiffTypeRational, tiffTypeSRational, tiffTypeDouble:
		return 8
	default:
		return 0
	}
}

func (tr *tiffReader) readBytes(offset, length uint64) ([]byte, error) {
	if length == 0 {
		return nil, nil
	}
	if offset > uint64(tr.size) || length > uint64(tr.size)-offset {
		return nil, errors.New("tiff offset out of bounds")
	}
	if _, err := tr.r.Seek(int64(offset), io.SeekStart); err != nil {
		return nil, err
	}
	buf := make([]byte, length)
	if _, err := io.ReadFull(tr.r, buf); err != nil {
		return nil, err
	}
	return buf, nil
}

func (tr *tiffReader) readIFD(offset uint32) ([]tiffEntry, uint32, error) {
	if offset == 0 || int64(offset)+2 > tr.size {
		return nil, 0, errors.New("invalid IFD offset")
	}
	if _, err := tr.r.Seek(int64(offset), io.SeekStart); err != nil {
		return nil, 0, err
	}
	var countBuf [2]byte
	if _, err := io.ReadFull(tr.r, countBuf[:]); err != nil {
		return nil, 0, err
	}
	count := int(tr.order.Uint16(countBuf[:]))
	if count > maxIFDEntries {
		return nil, 0, fmt.Errorf("too many IFD entries: %d", count)
	}
	need := int64(offset) + 2 + int64(count)*12 + 4
	if need > tr.size {
		return nil, 0, errors.New("truncated IFD")
	}
	buf := make([]byte, count*12+4)
	if _, err := io.ReadFull(tr.r, buf); err != nil {
		return nil, 0, err
	}
	entries := make([]tiffEntry, count)
	for i := 0; i < count; i++ {
		off := i * 12
		entries[i] = tiffEntry{
			tag:   tr.order.Uint16(buf[off : off+2]),
			typ:   tr.order.Uint16(buf[off+2 : off+4]),
			count: tr.order.Uint32(buf[off+4 : off+8]),
		}
		copy(entries[i].raw[:], buf[off+8:off+12])
	}
	nextIFD := tr.order.Uint32(buf[count*12 : count*12+4])
	return entries, nextIFD, nil
}

func (tr *tiffReader) entryBytes(e tiffEntry, limit uint64) ([]byte, error) {
	elem := tiffTypeSize(e.typ)
	if elem == 0 || e.count == 0 {
		return nil, errors.New("unsupported TIFF value")
	}
	total := uint64(e.count) * elem
	if total > limit {
		return nil, errors.New("TIFF tag value exceeds limit")
	}
	if total <= 4 {
		out := make([]byte, total)
		copy(out, e.raw[:total])
		return out, nil
	}
	offset := uint64(tr.order.Uint32(e.raw[:]))
	return tr.readBytes(offset, total)
}

func (tr *tiffReader) entryInts(e tiffEntry) ([]uint32, bool) {
	if e.count == 0 || e.count > 1024 {
		return nil, false
	}
	switch e.typ {
	case tiffTypeShort:
		raw, err := tr.entryBytes(e, 4096)
		if err != nil {
			return nil, false
		}
		out := make([]uint32, e.count)
		for i := range out {
			out[i] = uint32(tr.order.Uint16(raw[i*2 : i*2+2]))
		}
		return out, true
	case tiffTypeLong, tiffTypeIFD:
		raw, err := tr.entryBytes(e, 4096)
		if err != nil {
			return nil, false
		}
		out := make([]uint32, e.count)
		for i := range out {
			out[i] = tr.order.Uint32(raw[i*4 : i*4+4])
		}
		return out, true
	case tiffTypeByte:
		raw, err := tr.entryBytes(e, 1024)
		if err != nil {
			return nil, false
		}
		out := make([]uint32, e.count)
		for i := range out {
			out[i] = uint32(raw[i])
		}
		return out, true
	}
	return nil, false
}

func (tr *tiffReader) entryFirstInt(e tiffEntry) (uint32, bool) {
	vals, ok := tr.entryInts(e)
	if !ok || len(vals) == 0 {
		return 0, false
	}
	return vals[0], true
}

func (tr *tiffReader) entryString(e tiffEntry) (string, bool) {
	if e.typ != tiffTypeASCII || e.count == 0 {
		return "", false
	}
	raw, err := tr.entryBytes(e, 4096)
	if err != nil {
		return "", false
	}
	return strings.TrimRight(string(raw), "\x00 \t\r\n"), true
}

func (tr *tiffReader) entryRationals(e tiffEntry) ([]exifcommon.Rational, bool) {
	if (e.typ != tiffTypeRational && e.typ != tiffTypeSRational) || e.count == 0 || e.count > 64 {
		return nil, false
	}
	raw, err := tr.entryBytes(e, 512)
	if err != nil {
		return nil, false
	}
	out := make([]exifcommon.Rational, e.count)
	for i := range out {
		out[i] = exifcommon.Rational{
			Numerator:   tr.order.Uint32(raw[i*8 : i*8+4]),
			Denominator: tr.order.Uint32(raw[i*8+4 : i*8+8]),
		}
	}
	return out, true
}

func (tr *tiffReader) entryNumbersAsInts(e tiffEntry) ([]int, bool) {
	if vals, ok := tr.entryInts(e); ok {
		out := make([]int, len(vals))
		for i, v := range vals {
			out[i] = int(v)
		}
		return out, true
	}
	if rats, ok := tr.entryRationals(e); ok {
		out := make([]int, len(rats))
		for i, r := range rats {
			if r.Denominator == 0 {
				return nil, false
			}
			out[i] = int(math.Round(float64(r.Numerator) / float64(r.Denominator)))
		}
		return out, true
	}
	return nil, false
}

func findTag(entries []tiffEntry, tag uint16) (tiffEntry, bool) {
	for _, e := range entries {
		if e.tag == tag {
			return e, true
		}
	}
	return tiffEntry{}, false
}

func resolvePreviewOrientation(ifd0Orient, previewOrient uint32, primaryW, primaryH, previewW, previewH int) uint32 {
	if previewOrient != 0 {
		return previewOrient
	}
	if ifd0Orient == 0 {
		return 1
	}
	// Embedded previews in rotated RAWs are often already stored in display orientation.
	if ifd0Orient >= 5 && ifd0Orient <= 8 && primaryW > 0 && primaryH > 0 && previewW > 0 && previewH > 0 {
		primaryWide := primaryW > primaryH
		primaryTall := primaryH > primaryW
		previewWide := previewW > previewH
		previewTall := previewH > previewW
		if (primaryWide && previewTall) || (primaryTall && previewWide) {
			return 1
		}
	}
	return ifd0Orient
}

func isJXLHeader(data []byte) bool {
	if len(data) >= 2 && data[0] == 0xFF && data[1] == 0x0A {
		return true
	}
	return len(data) >= 12 && string(data[:12]) == "\x00\x00\x00\x0CJXL \r\n\x87\n"
}

// Inspect parses a camera RAW or DNG container without reading raw sensor strips into memory.
func Inspect(path string) (*Inspection, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	kind, size, err := detectContainer(f)
	if err != nil {
		return nil, err
	}
	switch kind {
	case containerRAF:
		return inspectRAF(f, size)
	case containerCR3:
		insp, _, err := parseCR3(f, size, true)
		return insp, err
	case containerTIFF:
		return inspectTIFF(f)
	default:
		return nil, errors.New("unsupported RAW container")
	}
}

func inspectTIFF(r io.ReadSeeker) (*Inspection, error) {
	tr, firstIFD, err := openTIFFReader(r)
	if err != nil {
		return nil, err
	}

	res := &Inspection{}
	visited := make(map[uint32]bool)
	queue := []uint32{firstIFD}
	var fallbackW, fallbackH int

	for len(queue) > 0 && len(visited) < maxIFDs {
		off := queue[0]
		queue = queue[1:]
		if off == 0 || visited[off] {
			continue
		}
		visited[off] = true

		entries, nextIFD, err := tr.readIFD(off)
		if err != nil {
			if off == firstIFD {
				return nil, err
			}
			continue
		}
		if nextIFD != 0 && !visited[nextIFD] {
			queue = append(queue, nextIFD)
		}
		if sub, ok := findTag(entries, tagSubIFDs); ok {
			if subs, ok := tr.entryInts(sub); ok {
				for _, sOff := range subs {
					if sOff != 0 && !visited[sOff] {
						queue = append(queue, sOff)
					}
				}
			}
		}

		subfileType := uint32(0)
		hasSubfileType := false
		if e, ok := findTag(entries, tagNewSubfileType); ok {
			if v, ok := tr.entryFirstInt(e); ok {
				subfileType = v
				hasSubfileType = true
			}
		}

		var orient uint32
		if e, ok := findTag(entries, tagOrientation); ok {
			if v, ok := tr.entryFirstInt(e); ok {
				orient = v
			}
		}
		if off == firstIFD && orient != 0 {
			res.IFD0Orientation = orient
		}
		if e, ok := findTag(entries, tagPhotometricInterpretation); ok {
			if v, ok := tr.entryFirstInt(e); ok && (v == photometricCFA || v == photometricLinearRaw) {
				res.IsRawCFA = true
			}
		}

		var w, h int
		if e, ok := findTag(entries, tagImageWidth); ok {
			if v, ok := tr.entryFirstInt(e); ok {
				w = int(v)
			}
		}
		if e, ok := findTag(entries, tagImageLength); ok {
			if v, ok := tr.entryFirstInt(e); ok {
				h = int(v)
			}
		}
		if tr.magic == tiffMagicRW2 {
			var sw, sh int
			if e, ok := findTag(entries, tagRW2SensorWidth); ok {
				if v, ok := tr.entryFirstInt(e); ok {
					sw = int(v)
				}
			}
			if e, ok := findTag(entries, tagRW2SensorHeight); ok {
				if v, ok := tr.entryFirstInt(e); ok {
					sh = int(v)
				}
			}
			if sw > 0 && sh > 0 {
				w, h = sw, sh
			}
		}
		if e, ok := findTag(entries, tagDefaultCropSize); ok {
			if crop, ok := tr.entryNumbersAsInts(e); ok && len(crop) >= 2 && crop[0] > 0 && crop[1] > 0 {
				w, h = crop[0], crop[1]
			}
		}
		if w > 0 && h > 0 {
			if fallbackW == 0 {
				fallbackW, fallbackH = w, h
			}
			// Prefer a full-resolution primary IFD (NewSubfileType == 0) with larger area.
			if (!hasSubfileType || subfileType == 0) && w*h > res.Width*res.Height {
				res.Width, res.Height = w, h
			}
		}

		if p := tr.extractJPEGPreview(entries, orient); p != nil {
			if res.JPEGPreview == nil || p.Width*p.Height > res.JPEGPreview.Width*res.JPEGPreview.Height {
				res.JPEGPreview = p
			}
		}
		if p := tr.extractJXLPreview(entries, subfileType, hasSubfileType, w, h, orient); p != nil {
			if res.JXLPreview == nil || p.Width*p.Height > res.JXLPreview.Width*res.JXLPreview.Height {
				res.JXLPreview = p
			}
		}
	}

	if res.Width == 0 || res.Height == 0 {
		switch {
		case res.JPEGPreview != nil && res.JPEGPreview.Width > 0 && res.JPEGPreview.Height > 0:
			res.Width, res.Height = res.JPEGPreview.Width, res.JPEGPreview.Height
		case res.JXLPreview != nil && res.JXLPreview.Width > 0 && res.JXLPreview.Height > 0:
			res.Width, res.Height = res.JXLPreview.Width, res.JXLPreview.Height
		default:
			res.Width, res.Height = fallbackW, fallbackH
		}
	}

	if res.JPEGPreview != nil {
		res.JPEGPreview.Orientation = resolvePreviewOrientation(
			res.IFD0Orientation, res.JPEGPreview.Orientation,
			res.Width, res.Height, res.JPEGPreview.Width, res.JPEGPreview.Height,
		)
	}
	if res.JXLPreview != nil {
		res.JXLPreview.Orientation = resolvePreviewOrientation(
			res.IFD0Orientation, res.JXLPreview.Orientation,
			res.Width, res.Height, res.JXLPreview.Width, res.JXLPreview.Height,
		)
	}

	return res, nil
}

func (tr *tiffReader) extractJPEGPreview(entries []tiffEntry, orient uint32) *Preview {
	decodeCandidate := func(data []byte) *Preview {
		// Reject Lossless JPEG raw sensor strips (SOF3 0xFFC3) and malformed streams.
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
			return nil
		}
		return &Preview{
			Data:        data,
			Width:       cfg.Width,
			Height:      cfg.Height,
			Orientation: orient,
		}
	}
	tryOffset := func(off, length uint32) *Preview {
		if length == 0 || length > maxPreviewBytes {
			return nil
		}
		data, err := tr.readBytes(uint64(off), uint64(length))
		if err != nil {
			return nil
		}
		return decodeCandidate(data)
	}

	if offTag, ok := findTag(entries, tagJPEGInterchangeFormat); ok {
		if lenTag, ok := findTag(entries, tagJPEGInterchangeFormatLn); ok {
			off, ok1 := tr.entryFirstInt(offTag)
			length, ok2 := tr.entryFirstInt(lenTag)
			if ok1 && ok2 {
				if p := tryOffset(off, length); p != nil {
					return p
				}
			}
		}
	}

	if tr.magic == tiffMagicRW2 {
		if jpgTag, ok := findTag(entries, tagRW2JpgFromRaw); ok && jpgTag.count > 0 && jpgTag.count <= maxPreviewBytes {
			if data, err := tr.entryBytes(jpgTag, maxPreviewBytes); err == nil {
				if p := decodeCandidate(data); p != nil {
					return p
				}
			}
		}
	}

	compTag, hasComp := findTag(entries, tagCompression)
	if !hasComp {
		return nil
	}
	comp, ok := tr.entryFirstInt(compTag)
	if !ok || (comp != compressionJPEG && comp != compressionOldJPEG) {
		return nil
	}
	offTag, hasOff := findTag(entries, tagStripOffsets)
	lenTag, hasLen := findTag(entries, tagStripByteCounts)
	if !hasOff || !hasLen {
		return nil
	}
	offs, ok1 := tr.entryInts(offTag)
	lens, ok2 := tr.entryInts(lenTag)
	if !ok1 || !ok2 || len(offs) != 1 || len(lens) != 1 {
		return nil
	}
	return tryOffset(offs[0], lens[0])
}

func (tr *tiffReader) extractJXLPreview(entries []tiffEntry, subfileType uint32, hasSubfileType bool, w, h int, orient uint32) *Preview {
	if !hasSubfileType || subfileType&1 == 0 {
		return nil
	}
	compTag, ok := findTag(entries, tagCompression)
	if !ok {
		return nil
	}
	comp, ok := tr.entryFirstInt(compTag)
	if !ok || comp != compressionJPEGXL {
		return nil
	}
	offTag, hasOff := findTag(entries, tagStripOffsets)
	lenTag, hasLen := findTag(entries, tagStripByteCounts)
	if !hasOff || !hasLen {
		return nil
	}
	offs, ok1 := tr.entryInts(offTag)
	lens, ok2 := tr.entryInts(lenTag)
	if !ok1 || !ok2 || len(offs) != 1 || len(lens) != 1 {
		return nil
	}
	length := lens[0]
	if length == 0 || length > maxPreviewBytes {
		return nil
	}
	data, err := tr.readBytes(uint64(offs[0]), uint64(length))
	if err != nil || !isJXLHeader(data) {
		return nil
	}
	return &Preview{
		Data:        data,
		Width:       w,
		Height:      h,
		Orientation: orient,
	}
}

func inspectRAF(r io.ReadSeeker, size int64) (*Inspection, error) {
	data, err := readRAFPreviewBytes(r, size)
	if err != nil {
		return nil, err
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, errors.New("invalid embedded RAF JPEG preview")
	}
	orient := jpegExifOrientation(data)
	return &Inspection{
		Width:           cfg.Width,
		Height:          cfg.Height,
		IFD0Orientation: orient,
		JPEGPreview: &Preview{
			Data:        data,
			Width:       cfg.Width,
			Height:      cfg.Height,
			Orientation: orient,
		},
	}, nil
}

func readRAFPreviewBytes(r io.ReadSeeker, size int64) ([]byte, error) {
	if size < 92 {
		return nil, errors.New("RAF header too short")
	}
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	var hdr [92]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	if string(hdr[:len(rafMagic)]) != rafMagic {
		return nil, errors.New("invalid RAF magic")
	}
	off := uint64(binary.BigEndian.Uint32(hdr[84:88]))
	length := uint64(binary.BigEndian.Uint32(hdr[88:92]))
	if length == 0 || length > maxPreviewBytes || off > uint64(size) || length > uint64(size)-off {
		return nil, errors.New("RAF preview offset out of bounds")
	}
	if _, err := r.Seek(int64(off), io.SeekStart); err != nil {
		return nil, err
	}
	buf := make([]byte, length)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	return buf, nil
}

func isCR3Header(r io.ReadSeeker, size int64) bool {
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return false
	}
	kind, start, end, ok := readBoxHeader(r, 0, size)
	if !ok || kind != "ftyp" || end-start < 4 {
		return false
	}
	n := min(int(end-start), 256)
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return false
	}
	if string(buf[:4]) == "crx " {
		return true
	}
	for i := 8; i+4 <= len(buf); i += 4 {
		if string(buf[i:i+4]) == "crx " {
			return true
		}
	}
	return false
}

func readBoxHeader(r io.ReadSeeker, pos, limit int64) (kind string, contentStart, boxEnd int64, ok bool) {
	if pos+8 > limit {
		return "", 0, 0, false
	}
	if _, err := r.Seek(pos, io.SeekStart); err != nil {
		return "", 0, 0, false
	}
	var hdr [8]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return "", 0, 0, false
	}
	size32 := binary.BigEndian.Uint32(hdr[0:4])
	kind = string(hdr[4:8])
	contentStart = pos + 8
	switch size32 {
	case 0:
		boxEnd = limit
	case 1:
		if pos+16 > limit {
			return "", 0, 0, false
		}
		var ext [8]byte
		if _, err := io.ReadFull(r, ext[:]); err != nil {
			return "", 0, 0, false
		}
		size64 := binary.BigEndian.Uint64(ext[:])
		if size64 < 16 || size64 > uint64(limit-pos) {
			return "", 0, 0, false
		}
		contentStart = pos + 16
		boxEnd = pos + int64(size64)
	default:
		if size32 < 8 || int64(size32) > limit-pos {
			return "", 0, 0, false
		}
		boxEnd = pos + int64(size32)
	}
	if boxEnd < contentStart || boxEnd > limit {
		return "", 0, 0, false
	}
	return kind, contentStart, boxEnd, true
}

func parseCR3(r io.ReadSeeker, size int64, wantPreview bool) (*Inspection, Metadata, error) {
	var meta Metadata
	var dt, dto, ot, oto string
	var prvw, thmb *Preview
	var cmtW, cmtH int

	readExact := func(start, length int64) ([]byte, error) {
		if length <= 0 {
			return nil, errors.New("empty box")
		}
		if _, err := r.Seek(start, io.SeekStart); err != nil {
			return nil, err
		}
		buf := make([]byte, length)
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, err
		}
		return buf, nil
	}

	decodeJPEG := func(data []byte) *Preview {
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
			return nil
		}
		return &Preview{
			Data:   data,
			Width:  cfg.Width,
			Height: cfg.Height,
		}
	}

	pos := int64(0)
	for count := 0; count < maxCR3Boxes && pos+8 <= size; count++ {
		kind, start, end, ok := readBoxHeader(r, pos, size)
		if !ok {
			break
		}
		pos = end

		switch kind {
		case "uuid":
			if !wantPreview || end-start <= 48 {
				continue
			}
			uuid, err := readExact(start, 16)
			if err != nil || string(uuid) != cr3UUIDCanonPrev {
				continue
			}
			xdata, err := readExact(start+16, 32)
			if err != nil || string(xdata[12:16]) != "PRVW" {
				continue
			}
			jpegLen := end - (start + 48)
			if jpegLen > 0 && jpegLen <= maxPreviewBytes {
				if data, err := readExact(start+48, jpegLen); err == nil {
					if p := decodeJPEG(data); p != nil {
						prvw = p
					}
				}
			}
		case "moov":
			mPos := start
			for mCount := 0; mCount < maxCR3Boxes && mPos+8 <= end; mCount++ {
				mKind, mStart, mEnd, ok := readBoxHeader(r, mPos, end)
				if !ok {
					break
				}
				mPos = mEnd
				if mKind != "uuid" || mEnd-mStart < 16 {
					continue
				}
				uuid, err := readExact(mStart, 16)
				if err != nil || string(uuid) != cr3UUIDCanon {
					continue
				}
				cPos := mStart + 16
				for cCount := 0; cCount < maxCR3Boxes && cPos+8 <= mEnd; cCount++ {
					cKind, cStart, cEnd, ok := readBoxHeader(r, cPos, mEnd)
					if !ok {
						break
					}
					cPos = cEnd
					cLen := cEnd - cStart
					switch cKind {
					case "CMT1", "CMT2", "CMT4":
						if cLen <= 8 || cLen > maxCMTBoxBytes {
							continue
						}
						payload, err := readExact(cStart, cLen)
						if err != nil {
							continue
						}
						tr, firstIFD, err := openTIFFReader(bytes.NewReader(payload))
						if err != nil {
							continue
						}
						entries, _, err := tr.readIFD(firstIFD)
						if err != nil {
							continue
						}
						switch cKind {
						case "CMT1":
							collectIFD0Tags(tr, entries, &meta, &dt)
							if e, ok := findTag(entries, tagImageWidth); ok {
								if v, ok := tr.entryFirstInt(e); ok {
									cmtW = int(v)
								}
							}
							if e, ok := findTag(entries, tagImageLength); ok {
								if v, ok := tr.entryFirstInt(e); ok {
									cmtH = int(v)
								}
							}
						case "CMT2":
							collectExifTags(tr, entries, &meta, &dto, &ot, &oto)
						case "CMT4":
							readGPS(tr, entries, &meta.GPS)
						}
					case "THMB":
						if wantPreview && prvw == nil && cLen > 16 && cLen <= maxPreviewBytes {
							if data, err := readExact(cStart+16, cLen-16); err == nil {
								if p := decodeJPEG(data); p != nil {
									thmb = p
								}
							}
						}
					}
				}
			}
		}
	}

	finalizeMetadataTime(&meta, dt, dto, ot, oto)
	insp := &Inspection{IFD0Orientation: meta.Orientation}
	preview := prvw
	if preview == nil {
		preview = thmb
	}
	if cmtW > 0 && cmtH > 0 {
		insp.Width, insp.Height = cmtW, cmtH
	} else if meta.PixelXDimension > 0 && meta.PixelYDimension > 0 {
		insp.Width, insp.Height = int(meta.PixelXDimension), int(meta.PixelYDimension)
	} else if preview != nil {
		insp.Width, insp.Height = preview.Width, preview.Height
	}
	if preview != nil {
		preview.Orientation = resolvePreviewOrientation(
			meta.Orientation, jpegExifOrientation(preview.Data),
			insp.Width, insp.Height, preview.Width, preview.Height,
		)
		insp.JPEGPreview = preview
	}
	return insp, meta, nil
}

// ReadMetadata extracts EXIF and GPS metadata from a RAW file without loading the full image into memory.
func ReadMetadata(path string) Metadata {
	f, err := os.Open(path)
	if err != nil {
		return Metadata{}
	}
	defer f.Close()

	kind, size, err := detectContainer(f)
	if err != nil {
		return Metadata{}
	}
	switch kind {
	case containerRAF:
		data, err := readRAFPreviewBytes(f, size)
		if err != nil {
			return Metadata{}
		}
		return readJPEGApp1Exif(data)
	case containerCR3:
		_, meta, err := parseCR3(f, size, false)
		if err != nil {
			return Metadata{}
		}
		return meta
	case containerTIFF:
		meta := readTIFFMetadata(f)
		if !hasMetadataFields(meta) {
			if insp, err := inspectTIFF(f); err == nil && insp.JPEGPreview != nil {
				if fallback := readJPEGApp1Exif(insp.JPEGPreview.Data); hasMetadataFields(fallback) {
					return fallback
				}
			}
		}
		return meta
	default:
		return Metadata{}
	}
}

func hasMetadataFields(m Metadata) bool {
	return m.Make != "" || m.Model != "" || m.Orientation != 0 || !m.Time.IsZero() || m.GPS.Has ||
		m.LensMake != "" || m.LensModel != "" || m.PixelXDimension != 0 || m.PixelYDimension != 0 ||
		m.ExposureTime.Numerator != 0 || m.ExposureTime.Denominator != 0
}

func readTIFFMetadata(r io.ReadSeeker) Metadata {
	var res Metadata
	tr, firstIFD, err := openTIFFReader(r)
	if err != nil {
		return res
	}
	ifd0, _, err := tr.readIFD(firstIFD)
	if err != nil {
		return res
	}

	var dateTime, dateTimeOriginal, offsetTime, offsetTimeOriginal string
	collectIFD0Tags(tr, ifd0, &res, &dateTime)
	// Some cameras (e.g. Insta360 Ace Pro) place EXIF tags directly in IFD0
	// without an ExifIFD pointer. Collect them first, then let ExifIFD override.
	collectExifTags(tr, ifd0, &res, &dateTimeOriginal, &offsetTime, &offsetTimeOriginal)
	if e, ok := findTag(ifd0, tagExifIFD); ok {
		if exifOff, ok := tr.entryFirstInt(e); ok && exifOff != 0 {
			if exifEntries, _, err := tr.readIFD(exifOff); err == nil {
				collectExifTags(tr, exifEntries, &res, &dateTimeOriginal, &offsetTime, &offsetTimeOriginal)
			}
		}
	}
	finalizeMetadataTime(&res, dateTime, dateTimeOriginal, offsetTime, offsetTimeOriginal)
	if e, ok := findTag(ifd0, tagGPSIFD); ok {
		if gpsOff, ok := tr.entryFirstInt(e); ok && gpsOff != 0 {
			if gpsEntries, _, err := tr.readIFD(gpsOff); err == nil {
				readGPS(tr, gpsEntries, &res.GPS)
			}
		}
	}
	return res
}

func collectIFD0Tags(tr *tiffReader, entries []tiffEntry, res *Metadata, dateTime *string) {
	if e, ok := findTag(entries, tagMake); ok {
		res.Make, _ = tr.entryString(e)
	}
	if e, ok := findTag(entries, tagModel); ok {
		res.Model, _ = tr.entryString(e)
	}
	if e, ok := findTag(entries, tagOrientation); ok {
		if v, ok := tr.entryFirstInt(e); ok {
			res.Orientation = v
		}
	}
	if e, ok := findTag(entries, tagDateTime); ok {
		*dateTime, _ = tr.entryString(e)
	}
}

func collectExifTags(tr *tiffReader, entries []tiffEntry, res *Metadata, dateTimeOriginal, offsetTime, offsetTimeOriginal *string) {
	if tag, ok := findTag(entries, tagExposureTime); ok {
		if rats, ok := tr.entryRationals(tag); ok && len(rats) > 0 {
			res.ExposureTime = NormalizeExposureTime(rats[0])
		}
	}
	if tag, ok := findTag(entries, tagFNumber); ok {
		if rats, ok := tr.entryRationals(tag); ok && len(rats) > 0 && rats[0].Denominator != 0 {
			if v := round2(rationalFloat(rats[0])); v > 0 {
				res.FNumber = v
			}
		}
	}
	if tag, ok := findTag(entries, tagExposureProgram); ok {
		if v, ok := tr.entryFirstInt(tag); ok {
			if name := ExposureProgramName(v); name != "" {
				res.ExposureProgram = name
			}
		}
	}
	if tag, ok := findTag(entries, tagISOSpeedRatings); ok {
		if v, ok := tr.entryFirstInt(tag); ok && v > 0 {
			res.ISO = v
		}
	}
	if tag, ok := findTag(entries, tagFocalLength); ok {
		if rats, ok := tr.entryRationals(tag); ok && len(rats) > 0 && rats[0].Denominator != 0 {
			if v := round2(rationalFloat(rats[0])); v > 0 {
				res.FocalLength = v
			}
		}
	}
	if tag, ok := findTag(entries, tagFocalLengthIn35mmFilm); ok {
		if v, ok := tr.entryFirstInt(tag); ok && v > 0 {
			res.FocalLength35mm = v
		}
	}
	if tag, ok := findTag(entries, tagDateTimeOriginal); ok {
		*dateTimeOriginal, _ = tr.entryString(tag)
	}
	if tag, ok := findTag(entries, tagOffsetTime); ok {
		if ot, ok := tr.entryString(tag); ok && ot != "" {
			*offsetTime = ot
		}
	}
	if tag, ok := findTag(entries, tagOffsetTimeOriginal); ok {
		*offsetTimeOriginal, _ = tr.entryString(tag)
	}
	if tag, ok := findTag(entries, tagPixelXDimension); ok {
		if v, ok := tr.entryFirstInt(tag); ok {
			res.PixelXDimension = v
		}
	}
	if tag, ok := findTag(entries, tagPixelYDimension); ok {
		if v, ok := tr.entryFirstInt(tag); ok {
			res.PixelYDimension = v
		}
	}
	if tag, ok := findTag(entries, tagLensMake); ok {
		res.LensMake, _ = tr.entryString(tag)
	}
	if tag, ok := findTag(entries, tagLensModel); ok {
		res.LensModel, _ = tr.entryString(tag)
	}
}

func finalizeMetadataTime(res *Metadata, dateTime, dateTimeOriginal, offsetTime, offsetTimeOriginal string) {
	if dateTimeOriginal != "" {
		dateTime = dateTimeOriginal
	}
	if offsetTime == "" {
		offsetTime = "+00:00"
	}
	if offsetTimeOriginal != "" {
		offsetTime = offsetTimeOriginal
	}
	if dateTime != "" {
		res.Time, _ = time.Parse("2006:01:02 15:04:05-07:00", dateTime+offsetTime)
	}
}

func readJPEGApp1Exif(jpegBytes []byte) Metadata {
	raw := extractJPEGApp1Payload(jpegBytes)
	if len(raw) == 0 {
		return Metadata{}
	}
	return readTIFFMetadata(bytes.NewReader(raw))
}

func extractJPEGApp1Payload(data []byte) []byte {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return nil
	}
	i := 2
	for i < len(data) && i < 1<<20 {
		if data[i] != 0xFF {
			return nil
		}
		for i < len(data) && data[i] == 0xFF {
			i++
		}
		if i >= len(data) {
			return nil
		}
		marker := data[i]
		i++
		if marker == 0xD9 || marker == 0xDA {
			return nil
		}
		if marker == 0x00 || marker == 0x01 || (marker >= 0xD0 && marker <= 0xD8) {
			continue
		}
		if i+2 > len(data) {
			return nil
		}
		segLen := int(binary.BigEndian.Uint16(data[i : i+2]))
		if segLen < 2 || i+segLen > len(data) {
			return nil
		}
		payload := data[i+2 : i+segLen]
		if marker == 0xE1 && len(payload) >= 6 && string(payload[:6]) == "Exif\x00\x00" {
			return payload[6:]
		}
		i += segLen
	}
	return nil
}

func jpegExifOrientation(data []byte) uint32 {
	raw := extractJPEGApp1Payload(data)
	if len(raw) == 0 {
		return 0
	}
	tr, firstIFD, err := openTIFFReader(bytes.NewReader(raw))
	if err != nil {
		return 0
	}
	entries, _, err := tr.readIFD(firstIFD)
	if err != nil {
		return 0
	}
	if e, ok := findTag(entries, tagOrientation); ok {
		if v, ok := tr.entryFirstInt(e); ok {
			return v
		}
	}
	return 0
}

func readGPS(tr *tiffReader, entries []tiffEntry, out *GPS) {
	latTag, hasLat := findTag(entries, 0x0002)
	lonTag, hasLon := findTag(entries, 0x0004)
	if !hasLat || !hasLon {
		return
	}
	latRats, ok1 := tr.entryRationals(latTag)
	lonRats, ok2 := tr.entryRationals(lonTag)
	if !ok1 || !ok2 || len(latRats) < 3 || len(lonRats) < 3 {
		return
	}
	latRef := "N"
	if e, ok := findTag(entries, 0x0001); ok {
		if s, ok := tr.entryString(e); ok && s != "" {
			latRef = strings.ToUpper(s[:1])
		}
	}
	lonRef := "E"
	if e, ok := findTag(entries, 0x0003); ok {
		if s, ok := tr.entryString(e); ok && s != "" {
			lonRef = strings.ToUpper(s[:1])
		}
	}
	latDeg, ok1 := gpsDMSDecimal(latRats, latRef == "S")
	lonDeg, ok2 := gpsDMSDecimal(lonRats, lonRef == "W")
	if !ok1 || !ok2 {
		return
	}

	out.Has = true
	out.LatitudeRef = latRef[0]
	out.LongitudeRef = lonRef[0]
	copy(out.LatitudeDMS[:], latRats[:3])
	copy(out.LongitudeDMS[:], lonRats[:3])
	out.Latitude = latDeg
	out.Longitude = lonDeg
	if e, ok := findTag(entries, 0x0006); ok {
		if rats, ok := tr.entryRationals(e); ok && len(rats) > 0 && rats[0].Denominator != 0 {
			out.Altitude = int(math.Round(rationalFloat(rats[0])))
			if ref, ok := findTag(entries, 0x0005); ok {
				if v, ok := tr.entryFirstInt(ref); ok && v == 1 {
					out.Altitude = -out.Altitude
				}
			}
		}
	}
}

func rationalFloat(r exifcommon.Rational) float64 {
	if r.Denominator == 0 {
		return 0
	}
	return float64(r.Numerator) / float64(r.Denominator)
}

func round2(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*100) / 100
}

// NormalizeExposureTime simplifies large EXIF shutter-speed fractions (e.g. 85898055/4294967295 -> 1/50).
func NormalizeExposureTime(r exifcommon.Rational) exifcommon.Rational {
	if r.Numerator == 0 || r.Denominator == 0 {
		return r
	}
	if r.Numerator < r.Denominator && r.Denominator > 10000 {
		if inv := uint32(math.Round(float64(r.Denominator) / float64(r.Numerator))); inv > 0 {
			return exifcommon.Rational{Numerator: 1, Denominator: inv}
		}
	}
	a, b := r.Numerator, r.Denominator
	for b != 0 {
		a, b = b, a%b
	}
	if a > 1 {
		return exifcommon.Rational{Numerator: r.Numerator / a, Denominator: r.Denominator / a}
	}
	return r
}

// ExposureProgramName maps standard EXIF ExposureProgram (0x8822) codes to display names.
func ExposureProgramName(code uint32) string {
	switch code {
	case 1:
		return "Manual"
	case 2:
		return "Normal"
	case 3:
		return "Aperture priority"
	case 4:
		return "Shutter priority"
	case 5:
		return "Creative"
	case 6:
		return "Action"
	case 7:
		return "Portrait"
	case 8:
		return "Landscape"
	default:
		return ""
	}
}

func gpsDMSDecimal(rats []exifcommon.Rational, negate bool) (float64, bool) {
	if len(rats) < 3 || rats[0].Denominator == 0 || rats[1].Denominator == 0 || rats[2].Denominator == 0 {
		return 0, false
	}
	deg := rationalFloat(rats[0]) + rationalFloat(rats[1])/60.0 + rationalFloat(rats[2])/3600.0
	if negate {
		deg = -deg
	}
	return deg, true
}

// HasExifOrientation reports whether an encoded image buffer contains an EXIF Orientation tag > 1.
func HasExifOrientation(data []byte) bool {
	head := data
	if len(head) > 128<<10 {
		head = head[:128<<10]
	}
	rawExif, err := exif.SearchAndExtractExifN(head, 0)
	if err != nil {
		return false
	}
	entries, _, err := exif.GetFlatExifDataUniversalSearch(rawExif, nil, true)
	if err != nil {
		return false
	}
	for _, tag := range entries {
		if tag.TagName != "Orientation" {
			continue
		}
		switch v := tag.Value.(type) {
		case []uint16:
			return len(v) > 0 && v[0] > 1
		case []uint32:
			return len(v) > 0 && v[0] > 1
		}
	}
	return false
}

// HasDcraw reports whether dcraw_emu is available for fallback RAW decoding.
func HasDcraw() bool {
	return executable.Find("dcraw_emu") != ""
}

// DcrawToTempTIFF renders src to a temporary TIFF using dcraw_emu when available.
func DcrawToTempTIFF(src string, halfSize bool) (string, func(), error) {
	bin := executable.Find("dcraw_emu")
	if bin == "" {
		return "", nil, errors.New("dcraw_emu not found")
	}
	dir, err := os.MkdirTemp("", "fily-dng-")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	dst := filepath.Join(dir, "decoded.tiff")
	args := []string{"-w", "-o", "1"}
	if halfSize {
		args = append(args, "-h")
	}
	args = append(args, "-T", "-Z", dst, src)
	out, err := executable.HideWindow(exec.Command(bin, args...)).CombinedOutput()
	if err != nil {
		cleanup()
		return "", nil, fmt.Errorf("dcraw_emu failed: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return dst, cleanup, nil
}
