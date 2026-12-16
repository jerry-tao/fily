package photos

import (
	"encoding/binary"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/dsoprea/go-exif/v3"
	exifcommon "github.com/dsoprea/go-exif/v3/common"
	"github.com/jerry-tao/fily/internal/dng"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/log"
	"github.com/sams96/rgeo"
)

const (
	maxJPEGHeaderScan = 1 << 20
	maxExifBlobBytes  = 2 << 20
	maxExifHeadWindow = 2 << 20
	maxExifTailWindow = 512 << 10
)

type BasicInfo struct {
	Width  int
	Height int
}

type ExifHuman struct {
	Make            string // 设备制造商
	Model           string // 设备型号
	LensMake        string // 镜头制造商
	LensModel       string // 镜头型号
	PixelXDimension uint32
	PixelYDimension uint32
	Orientation     uint32              // 0/1
	ExposureTime    exifcommon.Rational // 曝光时间
	ExposureProgram string              // 曝光程序
	FNumber         float64             // 光圈
	ISO             uint32              // 感光度
	FocalLength     float64             // 焦距 (mm)
	FocalLength35mm uint32              // 35mm 等效焦距 (mm)
	Time            time.Time
	Location        rgeo.Location
	GPSInfo         *db.GPSInfo
	Thumbnail       []byte

	// this info should be in basic file info
	FileModTime    time.Time
	FileCreateTime time.Time

	// Raw keep the all exif entries we got from the file.
	Raw []exif.ExifTag
}

// ReadExifFile extracts EXIF metadata from path using header-only or streaming
// container reads so large images are never read into memory in full.
func ReadExifFile(path string) (ExifHuman, error) {
	f, err := os.Open(path)
	if err != nil {
		return ExifHuman{}, err
	}
	defer f.Close()

	if dng.IsPath(path) || strings.EqualFold(filepath.Ext(path), ".tiff") {
		return readDNGExif(path), nil
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".gif":
		return ExifHuman{}, nil
	case ".jpg", ".jpeg":
		if raw := extractJPEGExif(f); len(raw) > 0 {
			return ReadExif(raw), nil
		}
		return ExifHuman{}, nil
	case ".png":
		if raw := extractPNGExif(f); len(raw) > 0 {
			return ReadExif(raw), nil
		}
		return ExifHuman{}, nil
	case ".webp":
		if raw := extractWebPExif(f); len(raw) > 0 {
			return ReadExif(raw), nil
		}
		return ExifHuman{}, nil
	default:
		if blob := vipsExifBlob(path); len(blob) > 0 {
			return ReadExif(blob), nil
		}
		return readBoundedExifWindow(f), nil
	}
}

func extractJPEGExif(r io.ReadSeeker) []byte {
	var soi [2]byte
	if _, err := io.ReadFull(r, soi[:]); err != nil || soi[0] != 0xFF || soi[1] != 0xD8 {
		return nil
	}
	var scanned int64 = 2
	for scanned < maxJPEGHeaderScan {
		var b [1]byte
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return nil
		}
		scanned++
		if b[0] != 0xFF {
			return nil
		}
		var marker byte = 0xFF
		for marker == 0xFF {
			if _, err := io.ReadFull(r, b[:]); err != nil {
				return nil
			}
			scanned++
			marker = b[0]
		}
		if marker == 0xD9 || marker == 0xDA {
			return nil
		}
		if marker == 0x00 || marker == 0x01 || (marker >= 0xD0 && marker <= 0xD8) {
			continue
		}
		var lenBuf [2]byte
		if _, err := io.ReadFull(r, lenBuf[:]); err != nil {
			return nil
		}
		scanned += 2
		segLen := int(binary.BigEndian.Uint16(lenBuf[:]))
		if segLen < 2 {
			return nil
		}
		payloadLen := int64(segLen - 2)
		if marker == 0xE1 && payloadLen >= 6 && payloadLen <= maxExifBlobBytes {
			var prefix [6]byte
			if _, err := io.ReadFull(r, prefix[:]); err != nil {
				return nil
			}
			scanned += 6
			if string(prefix[:]) == "Exif\x00\x00" {
				rest := make([]byte, payloadLen-6)
				if _, err := io.ReadFull(r, rest); err != nil {
					return nil
				}
				return rest
			}
			if _, err := r.Seek(payloadLen-6, io.SeekCurrent); err != nil {
				return nil
			}
			scanned += payloadLen - 6
			continue
		}
		if _, err := r.Seek(payloadLen, io.SeekCurrent); err != nil {
			return nil
		}
		scanned += payloadLen
	}
	return nil
}

func extractPNGExif(r io.ReadSeeker) []byte {
	const pngSig = "\x89PNG\r\n\x1a\n"
	var sig [8]byte
	if _, err := io.ReadFull(r, sig[:]); err != nil || string(sig[:]) != pngSig {
		return nil
	}
	var hdr [8]byte
	for {
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			return nil
		}
		length := binary.BigEndian.Uint32(hdr[0:4])
		kind := string(hdr[4:8])
		if kind == "eXIf" && length > 0 && length <= maxExifBlobBytes {
			data := make([]byte, length)
			if _, err := io.ReadFull(r, data); err != nil {
				return nil
			}
			return data
		}
		if kind == "IEND" {
			return nil
		}
		if _, err := r.Seek(int64(length)+4, io.SeekCurrent); err != nil {
			return nil
		}
	}
}

func extractWebPExif(r io.ReadSeeker) []byte {
	var hdr [12]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil || string(hdr[0:4]) != "RIFF" || string(hdr[8:12]) != "WEBP" {
		return nil
	}
	var chunk [8]byte
	for {
		if _, err := io.ReadFull(r, chunk[:]); err != nil {
			return nil
		}
		kind := string(chunk[0:4])
		length := binary.LittleEndian.Uint32(chunk[4:8])
		if kind == "EXIF" && length > 0 && length <= maxExifBlobBytes {
			data := make([]byte, length)
			if _, err := io.ReadFull(r, data); err != nil {
				return nil
			}
			return data
		}
		skip := int64(length) + int64(length&1)
		if _, err := r.Seek(skip, io.SeekCurrent); err != nil {
			return nil
		}
	}
}

func readBoundedExifWindow(r io.ReadSeeker) ExifHuman {
	head := make([]byte, maxExifHeadWindow)
	n, err := io.ReadFull(r, head)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return ExifHuman{}
	}
	if res := ReadExif(head[:n]); hasExifFields(res) {
		return res
	}
	size, err := r.Seek(0, io.SeekEnd)
	if err != nil || size <= maxExifHeadWindow {
		return ExifHuman{}
	}
	start := size - maxExifTailWindow
	if start < 0 {
		start = 0
	}
	if _, err := r.Seek(start, io.SeekStart); err != nil {
		return ExifHuman{}
	}
	tail, err := io.ReadAll(io.LimitReader(r, maxExifTailWindow))
	if err != nil {
		return ExifHuman{}
	}
	return ReadExif(tail)
}

func hasExifFields(res ExifHuman) bool {
	return res.Make != "" || res.Model != "" || res.Orientation != 0 || !res.Time.IsZero() || res.GPSInfo != nil ||
		res.LensMake != "" || res.LensModel != "" || res.PixelXDimension != 0 || res.PixelYDimension != 0 ||
		res.ExposureTime.Numerator != 0 || res.ExposureTime.Denominator != 0
}

// TODO need huge refactor after more understanding for exif
// ReadExif read exif from image file, if no exif found, return empty struct.
// Only return error when read file failed.
func ReadExif(data []byte) ExifHuman {
	var res ExifHuman
	rawExif, err := exif.SearchAndExtractExifN(data, 0)
	// no exif is expected
	if err != nil {
		return res
	}

	entries, _, err := exif.GetFlatExifDataUniversalSearch(rawExif, nil, true)
	if err != nil {
		return res
	}

	var timeRaw string
	offsetTime := "+00:00" // default UTC

	for _, v := range entries {
		// TODO type cast may crash
		timeRaw, offsetTime = processItem(v, &res, timeRaw, offsetTime)
	}

	timeRaw = timeRaw + offsetTime
	res.Time, _ = time.Parse("2006:01:02 15:04:05-07:00", timeRaw)
	ifdMapping, err := exifcommon.NewIfdMappingWithStandard()
	if err != nil {
		return res
	}

	ti := exif.NewTagIndex()
	_, index, err := exif.Collect(ifdMapping, ti, rawExif)
	if err != nil {
		return res
	}

	if ifd, found := index.Lookup[exif.ThumbnailFqIfdPath]; found {
		res.Thumbnail, _ = ifd.Thumbnail()
	}

	readLocation(index, &res)

	return res
}

func readLocation(index exif.IfdIndex, res *ExifHuman) {
	ifd, err := index.RootIfd.ChildWithIfdPath(exifcommon.IfdGpsInfoStandardIfdIdentity)
	if err == nil {
		gi, err := ifd.GpsInfo()
		if err == nil {
			start := time.Now()
			res.Location, err = readCity(gi.Latitude.Decimal(), gi.Longitude.Decimal())
			log.Debugf("read city success, city:%s,cost:%v", res.Location.City, time.Since(start))
			res.GPSInfo = (*db.GPSInfo)(gi)
			if err != nil {
				log.Errorf("read city error: %v", err)
			}
		}
	}
}

func processItem(tag exif.ExifTag, res *ExifHuman, timeRaw string, offsetTime string) (string, string) {
	switch tag.TagName {
	case "Make":
		if makeValue, ok := tag.Value.(string); ok {
			res.Make = makeValue
		}
	case "Model":
		if modelValue, ok := tag.Value.(string); ok {
			res.Model = modelValue
		}
	case "Orientation":
		switch orientation := tag.Value.(type) {
		case []uint16:
			if len(orientation) > 0 {
				res.Orientation = uint32(orientation[0])
			}
		case []uint32:
			if len(orientation) > 0 {
				res.Orientation = orientation[0]
			}
		}
	case "DateTime":
		if dateTime, ok := tag.Value.(string); ok {
			timeRaw = dateTime
		}
	case "OffsetTime":
		if ot, ok := tag.Value.(string); ok {
			offsetTime = ot
		}
	case "ExposureTime":
		if exposureTime, ok := tag.Value.([]exifcommon.Rational); ok && len(exposureTime) > 0 {
			res.ExposureTime = dng.NormalizeExposureTime(exposureTime[0])
		}
	case "ExposureProgram":
		if v, ok := firstExifUint(tag.Value); ok {
			if name := dng.ExposureProgramName(v); name != "" {
				res.ExposureProgram = name
			}
		}
	case "FNumber":
		if fnum, ok := tag.Value.([]exifcommon.Rational); ok && len(fnum) > 0 && fnum[0].Denominator != 0 {
			if v := math.Round(float64(fnum[0].Numerator)/float64(fnum[0].Denominator)*100) / 100; v > 0 {
				res.FNumber = v
			}
		}
	case "ISOSpeedRatings", "PhotographicSensitivity":
		if v, ok := firstExifUint(tag.Value); ok && v > 0 {
			res.ISO = v
		}
	case "FocalLength":
		if fl, ok := tag.Value.([]exifcommon.Rational); ok && len(fl) > 0 && fl[0].Denominator != 0 {
			if v := math.Round(float64(fl[0].Numerator)/float64(fl[0].Denominator)*100) / 100; v > 0 {
				res.FocalLength = v
			}
		}
	case "FocalLengthIn35mmFilm":
		if v, ok := firstExifUint(tag.Value); ok && v > 0 {
			res.FocalLength35mm = v
		}
	case "PixelXDimension":
		if pixelXDimension, ok := tag.Value.([]uint32); ok && len(pixelXDimension) > 0 {
			res.PixelXDimension = pixelXDimension[0]
		}
	case "PixelYDimension":
		if pixelYDimension, ok := tag.Value.([]uint32); ok && len(pixelYDimension) > 0 {
			res.PixelYDimension = pixelYDimension[0]
		}
	case "LensMake":
		if lensMake, ok := tag.Value.(string); ok {
			res.LensMake = lensMake
		}
	case "LensModel":
		if lensModel, ok := tag.Value.(string); ok {
			res.LensModel = lensModel
		}
	default:
		if !strings.HasPrefix(tag.TagName, "GPS") {
			log.Debug("unknown tag:", tag.TagName)
		}
	}

	return timeRaw, offsetTime
}

func firstExifUint(val any) (uint32, bool) {
	switch v := val.(type) {
	case []uint16:
		if len(v) > 0 {
			return uint32(v[0]), true
		}
	case []uint32:
		if len(v) > 0 {
			return v[0], true
		}
	case []uint8:
		if len(v) > 0 {
			return uint32(v[0]), true
		}
	}
	return 0, false
}

var cityData *rgeo.Rgeo

// TODO i18n
func readCity(lat float64, lon float64) (rgeo.Location, error) {
	var err error
	if cityData == nil {
		if cityData, err = rgeo.New(rgeo.Provinces10, rgeo.Cities10); err != nil {
			return rgeo.Location{}, err
		}
	}

	return cityData.ReverseGeocode([]float64{lon, lat})
}
