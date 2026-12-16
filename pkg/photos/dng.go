package photos

import (
	"errors"
	"math"

	"github.com/dsoprea/go-exif/v3"
	exifcommon "github.com/dsoprea/go-exif/v3/common"
	"github.com/jerry-tao/fily/internal/dng"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/log"
)

func readDNGExif(path string) ExifHuman {
	meta := dng.ReadMetadata(path)
	res := ExifHuman{
		Make:            meta.Make,
		Model:           meta.Model,
		LensMake:        meta.LensMake,
		LensModel:       meta.LensModel,
		PixelXDimension: meta.PixelXDimension,
		PixelYDimension: meta.PixelYDimension,
		Orientation:     meta.Orientation,
		ExposureTime:    meta.ExposureTime,
		ExposureProgram: meta.ExposureProgram,
		FNumber:         meta.FNumber,
		ISO:             meta.ISO,
		FocalLength:     meta.FocalLength,
		FocalLength35mm: meta.FocalLength35mm,
		Time:            meta.Time,
	}
	if meta.GPS.Has {
		toDeg := func(ref byte, dms [3]exifcommon.Rational) exif.GpsDegrees {
			val := func(r exifcommon.Rational) float64 {
				if r.Denominator == 0 {
					return 0
				}
				return float64(r.Numerator) / float64(r.Denominator)
			}
			return exif.GpsDegrees{
				Orientation: ref,
				Degrees:     val(dms[0]),
				Minutes:     val(dms[1]),
				Seconds:     val(dms[2]),
			}
		}
		res.GPSInfo = &db.GPSInfo{
			Latitude:  toDeg(meta.GPS.LatitudeRef, meta.GPS.LatitudeDMS),
			Longitude: toDeg(meta.GPS.LongitudeRef, meta.GPS.LongitudeDMS),
			Altitude:  int(math.Round(float64(meta.GPS.Altitude))),
		}
		loc, err := readCity(meta.GPS.Latitude, meta.GPS.Longitude)
		if err != nil {
			log.Errorf("read city error: %v", err)
		} else {
			res.Location = loc
		}
	}
	return res
}

func dngBasicImageInfo(path string) (BasicInfo, error) {
	insp, inspectErr := dng.Inspect(path)
	if inspectErr == nil {
		if insp.JPEGPreview != nil && insp.Width > 0 && insp.Height > 0 {
			return BasicInfo{Width: insp.Width, Height: insp.Height}, nil
		}
		if insp.JXLPreview != nil && insp.Width > 0 && insp.Height > 0 {
			if _, err := vipsBufferJPEGPreview(insp.JXLPreview.Data, 16, insp.JXLPreview.Orientation); err == nil {
				return BasicInfo{Width: insp.Width, Height: insp.Height}, nil
			}
		}
		if insp.Width > 0 && insp.Height > 0 && dng.HasDcraw() {
			return BasicInfo{Width: insp.Width, Height: insp.Height}, nil
		}
	}
	if tiffPath, cleanup, err := dng.DcrawToTempTIFF(path, true); err == nil {
		defer cleanup()
		info, err := vipsFileBasicImageInfo(tiffPath)
		if err == nil {
			if inspectErr == nil && insp.Width > 0 && insp.Height > 0 {
				return BasicInfo{Width: insp.Width, Height: insp.Height}, nil
			}
			return info, nil
		}
	} else if inspectErr == nil && insp.IsRawCFA {
		return BasicInfo{}, err
	}
	if info, err := vipsFileBasicImageInfo(path); err == nil {
		return info, nil
	}
	if inspectErr != nil {
		return BasicInfo{}, inspectErr
	}
	return BasicInfo{}, errors.New("unsupported or undecodable DNG")
}

func dngJPEGPreview(path string, size int) ([]byte, error) {
	insp, inspectErr := dng.Inspect(path)
	if inspectErr == nil {
		if insp.JPEGPreview != nil {
			if data, err := vipsBufferJPEGPreview(insp.JPEGPreview.Data, size, insp.JPEGPreview.Orientation); err == nil {
				return data, nil
			}
		}
		if insp.JXLPreview != nil {
			if data, err := vipsBufferJPEGPreview(insp.JXLPreview.Data, size, insp.JXLPreview.Orientation); err == nil {
				return data, nil
			}
		}
	}
	halfSize := size > 0 && size <= 1600
	if !halfSize && inspectErr == nil && (insp.Width >= 4000 || insp.Height >= 4000) {
		halfSize = true
	}
	tiffPath, cleanup, err := dng.DcrawToTempTIFF(path, halfSize)
	if err == nil {
		defer cleanup()
		return vipsFileJPEGPreview(tiffPath, size)
	}
	if inspectErr == nil && insp.IsRawCFA {
		return nil, err
	}
	return vipsFileJPEGPreview(path, size)
}

func dngSimilarityThumbnail(path string) ([]byte, error) {
	insp, inspectErr := dng.Inspect(path)
	if inspectErr == nil {
		if insp.JPEGPreview != nil {
			if data, err := vipsBufferSimilarityThumbnail(insp.JPEGPreview.Data, insp.JPEGPreview.Orientation); err == nil {
				return data, nil
			}
		}
		if insp.JXLPreview != nil {
			if data, err := vipsBufferSimilarityThumbnail(insp.JXLPreview.Data, insp.JXLPreview.Orientation); err == nil {
				return data, nil
			}
		}
	}
	tiffPath, cleanup, err := dng.DcrawToTempTIFF(path, true)
	if err == nil {
		defer cleanup()
		return vipsFileSimilarityThumbnail(tiffPath)
	}
	if inspectErr == nil && insp.IsRawCFA {
		return nil, err
	}
	return vipsFileSimilarityThumbnail(path)
}
