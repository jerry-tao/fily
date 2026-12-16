package db

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"os"
	"time"

	"github.com/dsoprea/go-exif/v3"
)

type ID int

// File represent a file in database
// eg bucket: documents file /fily/readme.md
// Bucket documents
// Name readme.md
// Path /fily/readme.md
// Directory /fily/
// Ext md
type File struct {
	HasImageFingerprint bool   `db:"has_image_fingerprint" json:"-"` // Populated for paths reported by the file watcher.
	PlayableAudio       bool   `db:"-" json:"playableAudio,omitempty"`
	PreviewType         string `db:"-" json:"previewType,omitempty"` // MIME type served by the file preview.

	ID        int       `db:"id"        json:"id"`
	BucketID  int       `db:"bucket_id" json:"bucketId"`
	Name      string    `db:"name"      json:"name"` // filepath.Base(filename)
	Checksum  []byte    `db:"checksum"  json:"checksum"`
	Size      int64     `db:"size"      json:"size"`
	ModTime   time.Time `db:"mod_time"  json:"modTime"`
	Directory string    `db:"directory" json:"directory"` // the directory of the file from bucket location
	// the full path of the file from bucket location
	//  TODO should not be unique, should be unique with bucket.
	// the full path of the file from bucket location, no slash suffix
	// if we have slash suffix, it will cause problem when query it.
	Path  string      `db:"path"   json:"path"`
	Ext   string      `db:"ext"    json:"ext"`
	Mod   os.FileMode `db:"mod"    json:"mod"`
	IsDir bool        `db:"is_dir" json:"isDir"`
	Files []*File     `db:"-"      json:"files"`
}

func (f *File) Columns() []string {
	return []string{
		"bucket_id",
		"name",
		"checksum",
		"size",
		"mod_time",
		"path",
		"directory",
		"ext",
		"is_dir",
		"mod",
	}
}

func (f *File) Values() []interface{} {
	return []interface{}{
		f.BucketID,
		f.Name,
		f.Checksum,
		f.Size,
		f.ModTime,
		f.Path,
		f.Directory,
		f.Ext,
		f.IsDir,
		f.Mod,
	}
}

func (f *File) Map() map[string]any {
	m := make(map[string]any)
	columns := f.Columns()
	values := f.Values()

	for i, v := range columns {
		m[v] = values[i]
	}

	return m
}

type Backup struct {
	Location   string `json:"location"`
	Encrypted  bool   `json:"encrypted"`
	Compressed bool   `json:"compressed"`
	Version    int    `json:"version"`
	// TODO add schedule
}

var ErrInvalidScanType = errors.New("invalid type")

// TODO it's maybe my lack of knowledge,
// but it must be value receiver to value and pointer receiver to scan.
type Backups []*Backup //nolint:recvcheck

func (b *Backups) Scan(src interface{}) error {
	if src == nil {
		return nil
	}

	switch v := src.(type) {
	case []byte:
		return json.Unmarshal(v, b)
	default:
		return ErrInvalidScanType
	}
}

func (b Backups) Value() (driver.Value, error) {
	return json.Marshal(b)
}

type Bucket struct {
	MarkerID     string `db:"marker_id" json:"-"`
	MarkerStatus string `db:"-" json:"markerStatus,omitempty"`
	// TODO support bucket level setting
	ID          int     `db:"id"          json:"id"`
	Name        string  `db:"name"        json:"name"` // currently the bucket name is used for url path, so it should be unique and url friendly
	Description string  `db:"description" json:"description"`
	Location    string  `db:"location"    json:"location"`
	Backups     Backups `db:"backups"     json:"backups"` // backup setting not support yet

	// The size does not need to be in database, it should be a memory cache.
	Size int64 `db:"size" json:"size"`
}

func (b *Bucket) Columns() []string {
	return []string{"name", "description", "location", "backups"}
}

func (b *Bucket) Values() []interface{} {
	return []interface{}{
		b.Name,
		b.Description,
		b.Location,
		b.Backups,
	}
}

func (b *Bucket) Map() map[string]any {
	m := make(map[string]any)
	columns := b.Columns()
	values := b.Values()

	for i, v := range columns {
		m[v] = values[i]
	}

	return m
}

type GPSInfo exif.GpsInfo //nolint:recvcheck

func (g *GPSInfo) Scan(src interface{}) error {
	if src == nil {
		return nil
	}

	switch v := src.(type) {
	case []byte:
		return json.Unmarshal(v, g) //nolint:musttag
	default:
		return ErrInvalidScanType
	}
}

func (g GPSInfo) Value() (driver.Value, error) {
	return json.Marshal(g) //nolint:musttag
}

type ExifTags []exif.ExifTag //nolint:recvcheck

func (e *ExifTags) Scan(src interface{}) error {
	if src == nil {
		return nil
	}

	switch v := src.(type) {
	case []byte:
		return json.Unmarshal(v, e)
	default:
		return ErrInvalidScanType
	}
}

func (e ExifTags) Value() (driver.Value, error) {
	return json.Marshal(e)
}

// TODO omitempty or use new struct for only id
// should at width and height
type Photo struct {
	SourceSize        *int64     `db:"source_size" json:"-"`
	SourceModTime     *time.Time `db:"source_mod_time" json:"-"`
	NeedsMetadataScan bool       `db:"needs_metadata_scan" json:"-"`
	ID                int        `db:"id"                json:"id"`
	FileID            *int       `db:"file_id"           json:"fileId"` // TODO could it scan null to 0?
	Checksum          []byte     `db:"checksum"          json:"checksum"`
	Width             int        `db:"width"             json:"width"`
	Height            int        `db:"height"            json:"height"`
	Make              string     `db:"make"              json:"make"`      // 设备制造商
	Model             string     `db:"model"             json:"model"`     // 设备型号
	LensMake          string     `db:"lens_make"         json:"lensMake"`  // 镜头制造商
	LensModel         string     `db:"lens_model"        json:"lensModel"` // 镜头型号
	PixelXDimension   uint32     `db:"pixel_x_dimension" json:"pixelXDimension"`
	PixelYDimension   uint32     `db:"pixel_y_dimension" json:"pixelYDimension"`
	Orientation       uint32     `db:"orientation"       json:"orientation"` // 0/1

	ExposureProgram string    `db:"exposure_program" json:"exposureProgram"` // 曝光程序
	FNumber         float64   `db:"f_number"         json:"fNumber"`         // 光圈
	ISO             uint32    `db:"iso"              json:"iso"`             // 感光度
	FocalLength     float64   `db:"focal_length"     json:"focalLength"`     // 焦距 (mm)
	FocalLength35mm uint32    `db:"focal_length_35mm" json:"focalLength35mm"` // 35mm 等效焦距 (mm)
	Time            time.Time `db:"time"             json:"time"`
	Country         string    `db:"country"          json:"country"`
	CountryLong     string    `db:"country_long"     json:"countryLong"`
	CountryCode2    string    `db:"country_code_2"   json:"countryCode2"`
	CountryCode3    string    `db:"country_code_3"   json:"countryCode3"`
	Continent       string    `db:"continent"        json:"continent"`
	Region          string    `db:"region"           json:"region"`
	SubRegion       string    `db:"sub_region"       json:"subRegion"`
	Province        string    `db:"province"         json:"province"`
	ProvinceCode    string    `db:"province_code"    json:"provinceCode"`
	City            string    `db:"city"             json:"city"`
	Video           bool      `db:"video"            json:"video"`
	Live            bool      `db:"live"             json:"live"`

	ExposureTimeNumerator   uint32 `db:"exposure_time_numerator"   json:"-"`            // 曝光时间分子
	ExposureTimeDenominator uint32 `db:"exposure_time_denominator" json:"-"`            // 曝光时间分母
	ExposureTime            string `db:"exposure_display"          json:"exposureTime"` // ExposureTimeNumerator/ExposureTimeDenominator
	// Location rgeo.Location  `json:"location"`
	GPSInfo  *GPSInfo `db:"gps_info"  json:"gpsInfo"`  // TODO this is json unfriendly, should be a string
	ExifTags ExifTags `db:"exif_tags" json:"exifTags"` // TODO this is json unfriendly, should be a string

	// This is join from file
	FileSize int64  `db:"file_size" json:"fileSize,omitempty"`
	FileName string `db:"file_name" json:"fileName"`
	FilePath string `db:"file_path" json:"filePath"`
	// This is join from bucket
	BucketID       int    `db:"bucket_id" json:"bucketId,omitempty"`
	BucketName     string `db:"bucket_name" json:"bucketName,omitempty"`
	BucketLocation string `db:"bucket_location" json:"bucketLocation"`
	BucketMarkerID string `db:"bucket_marker" json:"-"`
}

//// TODO how could this to be done in a better way
//// TODO return err?
//func (p *Photo) PostQuery() {
//	p.ExposureTime = fmt.Sprintf("%d/%d", p.ExposureTimeNumerator, p.ExposureTimeDenominator)
//	p.GPSInfo = new(exif.GpsInfo)
//	err := json.Unmarshal([]byte(p.GpsInfoRaw), p.GPSInfo)
//	if err != nil {
//		log.Errorf("unmarshal gps info error: %v", err)
//	}
//
//	p.ExifTags = make([]exif.ExifTag, 0)
//	err = json.Unmarshal([]byte(p.ExifRaw), &p.ExifTags)
//	if err != nil {
//		log.Errorf("unmarshal exif tags error: %v", err)
//	}
//}

func (p *Photo) Columns() []string {
	return []string{
		"source_size", "source_mod_time",
		"file_id",
		"checksum",
		"width",
		"height",
		"make",
		"model",
		"lens_make",
		"lens_model",
		"pixel_x_dimension",
		"pixel_y_dimension",
		"orientation",
		"exposure_time_numerator",
		"exposure_time_denominator",
		"exposure_program",
		"f_number",
		"iso",
		"focal_length",
		"focal_length_35mm",
		"time",
		"country",
		"country_long",
		"country_code_2",
		"country_code_3",
		"continent",
		"region",
		"sub_region",
		"province",
		"province_code",
		"city",
		"gps_info",
		"exif_tags",
		"video",
		"live",
	}
}

func (p *Photo) Values() []interface{} {
	return []interface{}{
		p.SourceSize, p.SourceModTime,
		p.FileID,
		p.Checksum,
		p.Width,
		p.Height,
		p.Make,
		p.Model,
		p.LensMake,
		p.LensModel,
		p.PixelXDimension,
		p.PixelYDimension,
		p.Orientation,
		p.ExposureTimeNumerator,
		p.ExposureTimeDenominator,
		p.ExposureProgram,
		p.FNumber,
		p.ISO,
		p.FocalLength,
		p.FocalLength35mm,
		p.Time,
		p.Country,
		p.CountryLong,
		p.CountryCode2,
		p.CountryCode3,
		p.Continent,
		p.Region,
		p.SubRegion,
		p.Province,
		p.ProvinceCode,
		p.City,
		p.GPSInfo,
		p.ExifTags,
		p.Video,
		p.Live,
	}
}

func (p *Photo) Map() map[string]any {
	m := make(map[string]any)
	columns := p.Columns()
	values := p.Values()

	for i, v := range columns {
		m[v] = values[i]
	}

	return m
}

type Album struct {
	ID          int    `db:"id"          json:"id"`
	Name        string `db:"name"        json:"name"`
	Description string `db:"description" json:"description"`
	CoverID     int    `db:"cover_id"    json:"coverId"`
}

func (a *Album) Columns() []string {
	return []string{"name", "description", "cover_id"}
}

func (a *Album) Values() []interface{} {
	return []interface{}{
		a.Name,
		a.Description,
		a.CoverID,
	}
}

func (a *Album) Map() map[string]any {
	m := make(map[string]any)
	columns := a.Columns()
	values := a.Values()

	for i, v := range columns {
		m[v] = values[i]
	}

	return m
}

type TypeItem struct {
	Key   string `db:"key"   json:"key"`
	Count int    `db:"count" json:"count"`
	Cover *Photo `db:"-"     json:"cover"` // TODO one id is enough
}

type Face struct {
	ID      int    `db:"id"       json:"id"`
	Name    string `db:"name"     json:"name"`
	Tag     string `db:"tag"      json:"tag"`
	CoverID int    `db:"cover_id" json:"coverId,omitempty"`
}

func (f *Face) Columns() []string {
	return []string{
		"name",
		"tag",
		"cover_id",
	}
}

func (f *Face) Values() []interface{} {
	return []interface{}{
		f.Name,
		f.Tag,
		f.CoverID,
	}
}

func (f *Face) Map() map[string]any {
	m := make(map[string]any)
	columns := f.Columns()
	values := f.Values()

	for i, v := range columns {
		m[v] = values[i]
	}

	return m
}

type Recognition struct {
	ID      int    `db:"id"       json:"id"`
	FaceID  int    `db:"face_id"  json:"faceId"`
	PhotoID int    `db:"photo_id" json:"photoId"`
	Top     int    `db:"top"      json:"top"`
	Right   int    `db:"right"    json:"right"`
	Bottom  int    `db:"bottom"   json:"bottom"`
	Left    int    `db:"left"     json:"left"`
	Photo   *Photo `db:"-"        json:"photo,omitempty"`
}

func (r *Recognition) Columns() []string {
	return []string{
		"face_id",
		"photo_id",
		"top",
		"right",
		"bottom",
		"left",
	}
}

func (r *Recognition) Values() []interface{} {
	return []interface{}{
		r.FaceID,
		r.PhotoID,
		r.Top,
		r.Right,
		r.Bottom,
		r.Left,
	}
}
