package photos

import (
	"strings"
	"time"

	"github.com/dsoprea/go-exif/v3"
	exifcommon "github.com/dsoprea/go-exif/v3/common"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/log"
	"github.com/sams96/rgeo"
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
			res.Orientation = uint32(orientation[0])
		case []uint32:
			res.Orientation = orientation[0]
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
		if exposureTime, ok := tag.Value.([]exifcommon.Rational); ok {
			res.ExposureTime = exposureTime[0]
		}
	case "PixelXDimension":
		if pixelXDimension, ok := tag.Value.([]uint32); ok {
			res.PixelXDimension = pixelXDimension[0]
		}
	case "PixelYDimension":
		if pixelYDimension, ok := tag.Value.([]uint32); ok {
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
