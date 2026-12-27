package photos

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jerry-tao/fily/pkg/cron"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/eventbus"
	"github.com/jerry-tao/fily/pkg/executable"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/log"
	"github.com/jerry-tao/fily/pkg/settings"
	"github.com/jerry-tao/fily/pkg/video"
	"golang.org/x/sync/singleflight"
)

func extensionSet(exts []string) map[string]bool {
	set := make(map[string]bool, len(exts))
	for _, ext := range exts {
		set[ext] = true
	}
	return set
}

var (
	supportedExtensions      = extensionSet(db.PhotoImageExtensions)
	supportedVideoExtensions = extensionSet(db.PhotoVideoExtensions)
)

const (
	LiveExtMov      = ".mov"
	LiveExtHeic     = ".heic"
	CompanionExtLRV = ".lrv"
)

type ImageInfo struct {
	File db.File
	Exif ExifHuman
}

// TODO we need update settings
var defaultSetting = settings.Setting{
	Version: 3,
	Group:   "Photos",
	Items: []*settings.SettingItem{
		{
			Name:        "Buckets",
			Key:         "buckets",
			Value:       []string{},
			Type:        settings.SettingTypeList,
			Description: "The buckets that the photos service will scan",
		},
		{
			Name:  "Thumbnail Location",
			Key:   "thumbnail-location",
			Value: "no-cache", // same-folder, tmp-folder, no-cache
			Type:  settings.SettingTypeString,
			Description: "The location of the thumbnail, " +
				"same-folder will store the thumbnail in the same folder with the original photo, " +
				"thumbnail-folder will store the thumbnail in a folder named thumbnail, " +
				"no-cache will not store the thumbnail",
		},
		{
			Name:  "Preview Location",
			Key:   "live-location",
			Value: "no-cache", // same-folder, tmp-folder, no-cache
			Type:  settings.SettingTypeString,
			Description: "The location of the live view, " +
				"some format is not support by browser, " +
				"so we need convert it to jpg , " +
				"same-folder will store the live view in the same folder with the original photo, " +
				"live-folder will store the live view in a folder named live, " +
				"no-cache will not store the live view",
		},
		{
			Name:        "Quarter Location",
			Key:         "quarter-location",
			Value:       "no-cache", // same-folder, tmp-folder, no-cache
			Type:        settings.SettingTypeString,
			Description: "The location of the ai process",
		},
		{
			Name: "Face Recognition", Key: "face-enabled", Value: false, Type: settings.SettingTypeBool, Description: "Enable local face recognition",
		},
		{
			Name:        "Face Number",
			Key:         "face-number",
			Value:       5, // same-folder, tmp-folder, no-cache
			Type:        settings.SettingTypeInt,
			Description: "At least how many face should be detected",
		},
	},
}

func NewService(db db.Database) *Service {
	videoService, err := video.NewService(video.ContextConfig{
		StreamSpec:        []video.StreamSpec{video.Origin},
		Format:            video.FormatMP4,
		SupportVideoCodec: []string{"h264"},
		SupportAudioCodec: []string{"aac"},
		HWAccel:           video.HWAccelAuto,
	})
	if err != nil {
		log.Error("video service fail:", err)
	}

	return &Service{
		db:      db,
		vs:      videoService,
		trigger: make(chan struct{}, 1),
	}
}

type Service struct {
	liveClips   singleflight.Group
	db          db.Database
	bm          sync.Mutex
	buckets     []int
	activeScans int
	pending     map[int]bool
	trigger     chan struct{}
	vs          *video.Service
}

func (s *Service) Start() error {
	if err := settings.Register(defaultSetting); err != nil {
		return err
	}
	// Repair source IDs left behind by buckets deleted in earlier versions.
	buckets, err := db.ListBucketConfigsLookup(s.db)
	if err != nil {
		return err
	}
	existing := make(map[int]bool, len(buckets))
	for _, bucket := range buckets {
		existing[bucket.ID] = true
	}
	if err := settings.FilterListInt(defaultSetting.Group, "buckets", func(id int) bool { return existing[id] }); err != nil {
		return err
	}
	if err := s.loadSources(); err != nil {
		return err
	}
	eventbus.Register("settings.update", func(args ...interface{}) {
		if len(args) == 0 || args[0] == defaultSetting.Group {
			s.OnBucketChange()
		}
	})
	eventbus.Register("bucket.change", func(args ...interface{}) {
		if len(args) != 1 {
			return
		}
		deleted, ok := args[0].(int)
		if !ok {
			return
		}
		if err := settings.FilterListInt(defaultSetting.Group, "buckets", func(id int) bool { return id != deleted }); err != nil {
			log.Error("remove deleted Photos source: ", err)
		}
	})

	if err := cron.UpdateTask(&cron.Job{
		Name: "indexPhoto", Spec: cron.Midnight, LogLevel: -1,
		Task: func(log.Logger) { s.queueScan(s.Sources()) },
	}); err != nil {
		return err
	}
	s.queueScan(s.Sources())
	go func() {
		defer deinit()
		for range s.trigger {
			s.bm.Lock()
			var buckets []int
			for _, id := range s.buckets {
				if s.pending[id] {
					buckets = append(buckets, id)
				}
			}
			s.pending = nil
			s.bm.Unlock()
			if err := s.scanBuckets(buckets); err != nil {
				log.Error("scan all fail:", err)
			}
		}
	}()

	return nil
}

func (s *Service) loadSources() error {
	s.bm.Lock()
	defer s.bm.Unlock()
	setting, err := settings.Get(defaultSetting.Group)
	if err != nil {
		return err
	}
	s.buckets = setting.ListInt("buckets")
	return nil
}

func (s *Service) OnBucketChange() {
	if err := s.loadSources(); err != nil {
		log.Error("load Photos sources: ", err)
		return
	}
	s.queueScan(s.Sources())
}

// QueueBucket never wakes unrelated photo sources during a large import.
func (s *Service) QueueBucket(id int) {
	s.queueScan([]int{id})
}

func (s *Service) queueScan(ids []int) {
	s.bm.Lock()
	defer s.bm.Unlock()
	for _, id := range ids {
		if slices.Contains(s.buckets, id) {
			if s.pending == nil {
				s.pending = make(map[int]bool)
			}
			s.pending[id] = true
		}
	}
	if len(s.pending) == 0 {
		return
	}
	select {
	case s.trigger <- struct{}{}:
	default:
	}
}

func (s *Service) Sources() []int {
	s.bm.Lock()
	defer s.bm.Unlock()
	return append([]int{}, s.buckets...)
}

func (s *Service) SetSource(id int, enabled bool) error {
	if !enabled {
		return settings.FilterListInt(defaultSetting.Group, "buckets", func(source int) bool { return source != id })
	}
	return settings.UpdateListInt(defaultSetting.Group, "buckets", func(ids []int) ([]int, error) {
		if _, err := s.db.GetBucketConfig(id); err != nil {
			return nil, err
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
		return ids, nil
	})
}

func (s *Service) library() db.PhotoReader {
	s.bm.Lock()
	defer s.bm.Unlock()
	return s.db.PhotosInBuckets(s.buckets)
}

type bucketScanResult struct {
	checked int
	issues  []db.NotificationDetail
	err     error
}

func (s *Service) scanBucket(bucketID int) bucketScanResult {
	now := time.Now()
	bucket, err := s.db.GetBucketConfig(bucketID)
	if err != nil {
		return bucketScanResult{err: err}
	}
	defer func() {
		log.Infof("finish check bucket:%s, time:%v", bucket.Name, time.Since(now))
	}()
	if err := fs.CheckBucketMarker(bucket.Location, bucket.MarkerID); err != nil {
		return bucketScanResult{err: err, issues: []db.NotificationDetail{bucket.IndexIssue("", err.Error())}}
	}
	files, _, err := s.db.ListPhotoFile(bucketID, 0, 0)
	if err != nil {
		return bucketScanResult{err: err, issues: []db.NotificationDetail{bucket.IndexIssue("", "读取来源失败："+err.Error())}}
	}

	result := bucketScanResult{checked: len(files)}
	for _, f := range files {
		err := s.scanFile(bucket, f)
		switch err {
		case nil, ErrAlreadyExist, ErrUnsupportedExt, ErrTmpFile:
		default:
			result.issues = append(result.issues, bucket.IndexIssue(f.Path, err.Error()))
			log.Warnf("scan file %s fail: %v", f.Path, err)
		}
	}
	return result
}

// ScanPaths updates photo metadata for the files published by a partial index.
func (s *Service) ScanPaths(bucket *db.Bucket, paths []string) {
	if !slices.Contains(s.Sources(), bucket.ID) || !slices.ContainsFunc(paths, isPhotoPath) {
		return
	}
	run := db.NewTaskRun("indexPhoto")
	if err := fs.CheckBucketMarker(bucket.Location, bucket.MarkerID); err != nil {
		log.Warnf("skip changed photos for %s: %v", bucket.Name, err)
		run.Status = db.TaskFailed
		run.Summary = fmt.Sprintf("「%s」：%s", bucket.Name, bucket.IndexIssue("", err.Error()).Reason)
		s.db.FinishTask(run, "")
		return
	}
	var checked, failed int
	seen := map[string]bool{}
	paths = slices.Clip(paths)
	for _, name := range paths {
		if ext := liveExtension(filepath.Ext(name)); ext != "" {
			paths = append(paths, replaceExt(name, ext), replaceExt(name, strings.ToUpper(ext)))
		}
		paths = append(paths, videoLRVCandidates(name)...)
	}
	for _, name := range paths {
		if seen[name] {
			continue
		}
		seen[name] = true
		if !isPhotoPath(name) {
			continue
		}
		f, err := s.db.GetFile(bucket.ID, name)
		if err != nil || f.IsDir {
			continue
		}
		checked++
		if err := s.scanFile(bucket, f); err != nil && err != ErrAlreadyExist && err != ErrTmpFile {
			failed++
			log.Warnf("scan changed photo %s: %v", name, err)
		}
	}
	if checked > 0 {
		run.Summary = fmt.Sprintf("「%s」增量检查了 %d 个文件，失败 %d 个。", bucket.Name, checked, failed)
		if failed > 0 {
			run.Status = db.TaskWarning
		}
		s.db.FinishTask(run, "")
	}
}

func isPhotoPath(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return supportedExtensions[ext] || supportedVideoExtensions[ext]
}

func (s *Service) checkLive(bucketID int, file *db.File) (bool, bool) {
	ext := liveExtension(file.Ext)
	if ext == "" {
		return false, false
	}
	for _, candidate := range []string{ext, strings.ToUpper(ext)} {
		companion, err := s.db.GetFile(bucketID, replaceExt(file.Path, candidate))
		if err == nil && companion != nil && !companion.IsDir {
			return true, strings.EqualFold(file.Ext, LiveExtMov)
		}
	}
	return false, false
}

func (s *Service) isPairedLRV(bucketID int, file *db.File) bool {
	for _, candidate := range lrvMainCandidates(file.Path) {
		main, err := s.db.GetFile(bucketID, candidate)
		if err == nil && main != nil && !main.IsDir {
			return true
		}
	}
	return false
}

func splitDirBase(p string) (dir, base string) {
	if idx := strings.LastIndex(p, "/"); idx >= 0 {
		return p[:idx+1], p[idx+1:]
	}
	return "", p
}

func lrvMainCandidates(p string) []string {
	dir, base := splitDirBase(p)
	ext := filepath.Ext(base)
	if !strings.EqualFold(ext, CompanionExtLRV) {
		return nil
	}
	stem := strings.TrimSuffix(base, ext)
	candidates := []string{
		dir + stem + ".mp4",
		dir + stem + ".MP4",
		dir + stem + ".mov",
		dir + stem + ".MOV",
	}
	if len(stem) > 2 && strings.EqualFold(stem[:2], "gl") {
		rest := stem[2:]
		for _, prefix := range []string{"GX", "gx", "GH", "gh"} {
			candidates = append(candidates, dir+prefix+rest+".mp4", dir+prefix+rest+".MP4")
		}
	}
	return candidates
}

func videoLRVCandidates(p string) []string {
	dir, base := splitDirBase(p)
	ext := filepath.Ext(base)
	if !strings.EqualFold(ext, ".mp4") && !strings.EqualFold(ext, ".mov") {
		return nil
	}
	stem := strings.TrimSuffix(base, ext)
	candidates := []string{
		dir + stem + ".lrv",
		dir + stem + ".LRV",
	}
	if strings.EqualFold(ext, ".mp4") && len(stem) > 2 && (strings.EqualFold(stem[:2], "gx") || strings.EqualFold(stem[:2], "gh")) {
		rest := stem[2:]
		candidates = append(candidates,
			dir+"GL"+rest+".lrv",
			dir+"GL"+rest+".LRV",
			dir+"gl"+rest+".lrv",
			dir+"gl"+rest+".LRV",
		)
	}
	return candidates
}

func (s *Service) ScanAll() error {
	return s.scanBuckets(s.Sources())
}

func (s *Service) scanBuckets(buckets []int) error {
	s.bm.Lock()
	s.activeScans++
	s.bm.Unlock()
	defer func() {
		s.bm.Lock()
		s.activeScans--
		s.bm.Unlock()
	}()
	if len(buckets) == 0 {
		return nil
	}
	run := db.NewTaskRun("indexPhoto")
	results := make([]bucketScanResult, len(buckets))
	var wg sync.WaitGroup
	for i, id := range buckets {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i] = s.scanBucket(id)
		}()
	}
	wg.Wait()

	var checked, failed, unavailable int
	var issues []db.NotificationDetail
	for i, result := range results {
		checked += result.checked
		issues = append(issues, result.issues...)
		if result.err != nil {
			unavailable++
			if len(result.issues) == 0 {
				issues = append(issues, db.NotificationDetail{
					BucketID: buckets[i], Bucket: fmt.Sprintf("存储桶 #%d", buckets[i]), Reason: "读取来源失败：" + result.err.Error(),
				})
			}
			log.Error("scan bucket fail: ", result.err)
		} else {
			failed += len(result.issues)
		}
	}
	title := "照片索引完成"
	run.Summary = fmt.Sprintf("共 %d 个来源，检查了 %d 个文件。", len(buckets), checked)
	if failed > 0 || unavailable > 0 {
		title = "照片索引有错误"
		run.Status = db.TaskWarning
		if unavailable == len(buckets) {
			run.Status = db.TaskFailed
		}
		run.Summary += fmt.Sprintf("文件失败 %d 个，来源读取失败 %d 个。", failed, unavailable)
	}
	s.db.FinishTask(run, title, issues...)
	return nil
}

func (s *Service) ScanActivity() (running, pending int) {
	s.bm.Lock()
	defer s.bm.Unlock()
	return s.activeScans, len(s.pending)
}

func liveExtension(ext string) string {
	switch strings.ToLower(ext) {
	case LiveExtMov:
		return LiveExtHeic
	case LiveExtHeic:
		return LiveExtMov
	}

	return ""
}

func (s *Service) CreateAlbum(album db.Album) error {
	return s.db.CreateAlbum(&album)
}

func (s *Service) ListAlbum() ([]*db.Album, error) {
	return s.library().ListAlbum()
}

func (s *Service) UpdateAlbum(album db.Album) error {
	return s.db.UpdateAlbum(&album)
}

func (s *Service) DeleteAlbum(id int) error {
	return s.db.DeleteAlbum(id)
}

func (s *Service) ListPhotos(bucketID, albumID int,
	city string, timeRange []int64,
	photoType db.PhotoType,
	offset, limit uint64,
) ([]*db.Photo, int64, error) {
	return s.library().ListPhotos(bucketID, albumID, city, timeRange, photoType, nil, offset, limit)
}

func (s *Service) ListGroupPhotos(group, key string, offset, limit uint64) ([]*db.Photo, int64, error) {
	return s.library().ListGroupPhotos(group, key, offset, limit)
}

func (s *Service) ListPhotoFolders() ([]db.PhotoFolder, error) {
	return s.library().ListPhotoFolders()
}

func (s *Service) ListFolderPhotos(bucketID int, directory string, offset, limit uint64) ([]*db.Photo, int64, error) {
	return s.library().ListFolderPhotos(bucketID, directory, offset, limit)
}

func (s *Service) ListCity() ([]db.TypeItem, error) {
	return s.library().GetPhotoGroup("city")
}

func (s *Service) ListDate() ([]db.TypeItem, error) {
	return s.library().GetPhotoGroup("date")
}

// TODO preview and live view should be a same function
func (s *Service) Preview(id int, strategy string) (*TmpImage, error) {
	photo, err := s.library().GetPhoto(id)
	if err != nil {
		return nil, err
	}

	if err := fs.CheckBucketMarker(photo.BucketLocation, photo.BucketMarkerID); err != nil {
		return nil, err
	}
	if photo.Video {
		return s.videoPreview(photo, strategy)
	}
	if browserSupportExt(filepath.Ext(photo.FileName)) && photo.Width <= 320 && photo.Height <= 320 {
		var (
			file *os.File
			stat os.FileInfo
		)
		file, err = fs.OpenInBucket(photo.BucketLocation, photo.FilePath)
		if err != nil {
			return nil, err
		}
		stat, err = file.Stat()
		if err != nil {
			file.Close()
			return nil, err
		}

		return &TmpImage{
			file,
			file.Name(),
			stat.ModTime(),
		}, nil
	}
	return GetTmpImage(photo.BucketLocation, photo.FilePath, thumbnailLocation(), strategy, 320)
}

func thumbnailLocation() string {
	loc := "no-cache"
	setting, err := settings.Get(defaultSetting.Group)
	if err == nil {
		if s := setting.String("thumbnail-location"); s != "" {
			loc = s
		}
	}
	return loc
}

func (s *Service) videoPreview(photo *db.Photo, strategy string) (*TmpImage, error) {
	origPath := filepath.Join(photo.BucketLocation, filepath.FromSlash(photo.FilePath))
	src := resolveVideoThumbnailSource(photo.BucketLocation, photo.FilePath)
	verifiedSrc, err := fs.VerifyPathInBucket(photo.BucketLocation, src)
	if err != nil {
		if src == origPath {
			return nil, err
		}
		verifiedSrc, err = fs.VerifyPathInBucket(photo.BucketLocation, origPath)
		if err != nil {
			return nil, err
		}
	}
	src = verifiedSrc
	srcStat, err := os.Stat(src)
	if err != nil {
		return nil, err
	}
	name := filepath.Base(photo.FilePath)
	loc := thumbnailLocation()
	var realPath string
	switch loc {
	case "same-folder":
		realPath = filepath.Join(photo.BucketLocation, filepath.Dir(photo.FilePath), fmt.Sprintf("%s.%s.jpg", name, strategy))
	case "tmp-folder":
		if err := os.MkdirAll(filepath.Join(photo.BucketLocation, ".tmp", strategy, filepath.Dir(photo.FilePath)), os.ModePerm); err != nil {
			log.Error("create dir fail:", err)
			return nil, err
		}
		realPath = filepath.Join(photo.BucketLocation, ".tmp", strategy, fmt.Sprintf("%s.%s.jpg", photo.FilePath, strategy))
	}
	if realPath != "" {
		if existing, err := os.Stat(realPath); err == nil && existing.Size() > 0 && !existing.ModTime().Before(srcStat.ModTime()) {
			file, err := os.Open(realPath)
			if err == nil {
				return &TmpImage{file, name + ".thumbnail.jpg", existing.ModTime()}, nil
			}
		}
	}
	data, err := extractVideoThumbnail(src, 320)
	if err != nil && src != origPath {
		if origStat, statErr := os.Stat(origPath); statErr == nil {
			if fallbackData, fallbackErr := extractVideoThumbnail(origPath, 320); fallbackErr == nil {
				data = fallbackData
				srcStat = origStat
				err = nil
			}
		}
	}
	if err != nil {
		return nil, err
	}
	if realPath == "" {
		return &TmpImage{&rsc{bytes.NewReader(data)}, name + ".thumbnail.jpg", srcStat.ModTime()}, nil
	}
	if err := os.WriteFile(realPath, data, 0o666); err != nil {
		return nil, err
	}
	file, err := os.Open(realPath)
	if err != nil {
		return nil, err
	}
	stat, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, err
	}
	return &TmpImage{file, name + ".thumbnail.jpg", stat.ModTime()}, nil
}

func resolveVideoThumbnailSource(base, relPath string) string {
	for _, candidate := range videoLRVCandidates(relPath) {
		p := filepath.Join(base, filepath.FromSlash(candidate))
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
			return p
		}
	}
	return filepath.Join(base, filepath.FromSlash(relPath))
}

func extractVideoThumbnail(src string, size int) ([]byte, error) {
	ffmpeg := executable.Find("ffmpeg")
	if ffmpeg == "" {
		return nil, video.ErrFFMpegNotFound
	}
	vf := fmt.Sprintf("scale='min(%d,iw)':'min(%d,ih)':force_original_aspect_ratio=decrease", size, size)
	cmd := executable.HideWindow(exec.Command(ffmpeg, "-nostdin", "-v", "error", "-i", src,
		"-frames:v", "1", "-an", "-sn", "-dn", "-vf", vf,
		"-f", "image2pipe", "-vcodec", "mjpeg", "pipe:1"))
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("ffmpeg thumbnail failed: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	if stdout.Len() == 0 {
		return nil, errors.New("ffmpeg produced empty thumbnail")
	}
	return stdout.Bytes(), nil
}

var ErrNoVideo = errors.New("no video")

//	exiftool -u -s IMG_8403.JPG | grep Apple_0x0011
//
// Apple_0x0011                    : C09DCB26-D321-4254-9F68-2E2E7FA16155
// $ exiftool -ContentIdentifier IMG_8403.MOV
// Content Identifier              : C09DCB26-D321-4254-9F68-2E2E7FA16155
func (s *Service) M3U8(id int) ([]byte, error) {
	photo, err := s.library().GetPhoto(id)
	if err != nil {
		return nil, err
	}
	if !photo.Video {
		return nil, ErrNoVideo
	}
	if err := fs.CheckBucketMarker(photo.BucketLocation, photo.BucketMarkerID); err != nil {
		return nil, err
	}
	if s.vs == nil {
		return nil, video.ErrFFMpegNotFound
	}
	videoPath, err := fs.VerifyPathInBucket(photo.BucketLocation, filepath.Join(photo.BucketLocation, photo.FilePath))
	if err != nil {
		return nil, err
	}
	ctx, err := s.vs.CreateContext(videoPath, &video.ContextConfig{
		StreamSpec:        []video.StreamSpec{video.Origin},
		Format:            video.FormatHLS,
		SupportVideoCodec: []string{"h264", "hevc"},
		SupportAudioCodec: []string{"aac"},
		TSGenerator:       s.videoTSGenerator,
		ListGenerator:     video.DefaultListGenerator,
		ChunkDuration:     6,
		MaxBuffer:         10,
		MinBuffer:         1,
		IdleTimeout:       30,
		HWAccel:           video.HWAccelAuto,
		TmpPath:           filepath.Join(photo.BucketLocation, ".tmp", "hls"),
	})
	if err != nil {
		return nil, err
	}

	r, err := ctx.Content()
	if err != nil {
		return nil, err
	}
	buf := &bytes.Buffer{}
	_, err = io.Copy(buf, r)
	if err != nil {
		return nil, err
	}

	return buf.Bytes(), nil
}

// TODO repeat code
func (s *Service) LiveView(id int, live bool) (*TmpImage, error) {
	photo, err := s.library().GetPhoto(id)
	if err != nil {
		return nil, err
	}
	if err := fs.CheckBucketMarker(photo.BucketLocation, photo.BucketMarkerID); err != nil {
		return nil, err
	}
	if live && photo.Live {
		return s.getVideo(photo.BucketLocation, photo)
	}
	ext := filepath.Ext(photo.FileName)
	if photo.Video || browserSupportExt(ext) {
		var file *os.File

		var stat os.FileInfo
		file, err = fs.OpenInBucket(photo.BucketLocation, photo.FilePath)
		if err != nil {
			return nil, err
		}
		stat, err = file.Stat()
		if err != nil {
			file.Close()
			return nil, err
		}

		name := file.Name()
		if photo.Video && strings.EqualFold(ext, CompanionExtLRV) {
			name = replaceExt(name, ".mp4")
		}

		return &TmpImage{
			file,
			name,
			stat.ModTime(),
		}, nil
	}

	loc := "no-cache"
	setting, err := settings.Get(defaultSetting.Group)
	if err == nil {
		s := setting.String("live-location")
		if s != "" {
			loc = s
		}
	}

	return GetTmpImage(photo.BucketLocation, photo.FilePath, loc, "live", 0)
}

func (s *Service) getVideo(location string, photo *db.Photo) (*TmpImage, error) {
	videoPath := filepath.Join(location, ".tmp", "live-video",
		filepath.Dir(photo.FilePath), fmt.Sprintf("%s.%s.mp4", filepath.Base(photo.FileName), "live"))
	_, err, _ := s.liveClips.Do(videoPath, func() (any, error) {
		// A MOV may have an uppercase extension on a case-sensitive source.
		mov := filepath.Join(location, replaceExt(photo.FilePath, LiveExtMov))
		source, err := os.Stat(mov)
		if os.IsNotExist(err) {
			mov = filepath.Join(location, replaceExt(photo.FilePath, ".MOV"))
			source, err = os.Stat(mov)
		}
		if err != nil {
			return nil, err
		}
		if existing, err := os.Stat(videoPath); err == nil && existing.Size() > 0 && !existing.ModTime().Before(source.ModTime()) {
			return nil, nil
		}
		return nil, s.cacheLiveClip(mov, videoPath)
	})
	if err != nil {
		return nil, err
	}
	f, err := os.Open(videoPath)
	if err != nil {
		return nil, err
	}
	stat, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	return &TmpImage{ReadSeekCloser: f, Name: videoPath, ModTime: stat.ModTime()}, nil
}

func (s *Service) cacheLiveClip(mov, dest string) error {
	if s.vs == nil {
		return errors.New("视频转换服务不可用")
	}
	ctx, err := s.vs.CreateContext(mov, &video.ContextConfig{})
	if err != nil {
		return err
	}
	defer ctx.Close()
	content, err := ctx.Content()
	if err != nil {
		return err
	}
	defer content.Close()

	dir := filepath.Dir(dest)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".live-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	n, copyErr := io.Copy(tmp, content)
	closeErr := tmp.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if n == 0 {
		return io.ErrUnexpectedEOF
	}
	return os.Rename(tmp.Name(), dest)
}

func replaceExt(filePath, newExt string) string {
	ext := filepath.Ext(filePath)
	return strings.TrimSuffix(filePath, ext) + newExt
}

func (s *Service) ListUndetectedPhotos(offset, limit uint64) ([]*db.Photo, int64, error) {
	return s.library().ListUndetectedPhotos(offset, limit)
}

func (s *Service) CreateFace(face *db.Face) error {
	return s.db.CreateFace(face)
}

func (s *Service) Recognize(recognition *db.Recognition) error {
	return s.db.CreateRecognition(recognition)
}

func (s *Service) Detected(id int) error {
	return s.db.CreateFaceDetect(id)
}

func (s *Service) DeleteFace(id int) error {
	return s.db.DeleteFace(id)
}

func (s *Service) ListFaces(n int) ([]*db.Face, error) {
	if n < 1 {
		setting, err := settings.Get(defaultSetting.Group)
		if err == nil {
			n = setting.Int("face-number")
		}
	}

	return s.library().ListFaces(n)
}

func (s *Service) UpdateFace(face *db.Face) error {
	return s.db.UpdateFace(face)
}

func (s *Service) DeleteRecognize(id int) error {
	return s.db.DeleteRecognize(id)
}

func (s *Service) ReRecognize(id int) error {
	return s.db.ReRecognize(id)
}

func (s *Service) ListRecognize(id int) ([]*db.Recognition, error) {
	return s.library().ListRecognize(id)
}

func (s *Service) videoTSGenerator(index int, _ *video.Stream, context *video.Context) string {
	return fmt.Sprintf("ts?index=%d&id=%s\n", index, context.ID())
}

var ErrContextNotFound = errors.New("context not found")

func (s *Service) TS(id string, index int) (io.ReadCloser, error) {
	if s.vs == nil {
		return nil, video.ErrFFMpegNotFound
	}
	context := s.vs.Context(id)
	if context == nil {
		return nil, ErrContextNotFound
	}
	stream := context.Stream("Origin")
	if stream == nil {
		return nil, video.ErrStreamNotFound
	}

	return stream.Chunk(index, index)
}

var (
	ErrUnsupportedExt = errors.New("unsupported extensions")
	ErrTmpFile        = errors.New("tmp file")
	ErrAlreadyExist   = errors.New("file already exists")
)

func (s *Service) checkFile(file *db.File, live, skip bool) error {
	// TODO should query ext, otherwith it will check everytime
	if !supportedExtensions[strings.ToLower(file.Ext)] && !supportedVideoExtensions[strings.ToLower(file.Ext)] {
		return ErrUnsupportedExt
	}

	if isGeneratedPreview(file.Name) {
		return ErrTmpFile
	}

	p, err := s.db.GetPhotoByFileID(file.ID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if skip {
		if p != nil {
			return s.db.DeletePhoto(p.ID)
		}
		return nil
	}
	if p != nil && !p.NeedsMetadataScan && p.Live == live {
		if len(file.Checksum) > 0 && bytes.Equal(p.Checksum, file.Checksum) {
			return ErrAlreadyExist
		}
		if len(file.Checksum) == 0 && len(p.Checksum) == 0 && p.SourceSize != nil && *p.SourceSize == file.Size &&
			p.SourceModTime != nil && p.SourceModTime.Equal(file.ModTime) {
			return ErrAlreadyExist
		}
	}

	return nil
}

func isGeneratedPreview(name string) bool {
	name = strings.ToLower(name)
	return strings.HasSuffix(name, ".live.jpg") || strings.HasSuffix(name, ".thumbnail.jpg") || strings.HasSuffix(name, ".quarter.jpg")
}

func (s *Service) scanFile(bucket *db.Bucket, file *db.File) error {
	if file.BucketID != bucket.ID {
		return fmt.Errorf("file %d belongs to bucket %d, cannot scan from bucket %d", file.ID, file.BucketID, bucket.ID)
	}
	live, skip := s.checkLive(bucket.ID, file)
	if !skip && s.isPairedLRV(bucket.ID, file) {
		skip = true
	}
	if err := s.checkFile(file, live, skip); err != nil || skip {
		return err
	}
	if err := fs.CheckBucketMarker(bucket.Location, bucket.MarkerID); err != nil {
		return err
	}

	var (
		err       error
		raw       ExifHuman
		basicInfo BasicInfo
	)
	if supportedExtensions[strings.ToLower(file.Ext)] {
		basicInfo, raw, err = s.resolveExif(bucket, file)
		if err != nil {
			return err
		}
	}

	photo := &db.Photo{
		FileID:                  &file.ID,
		SourceSize:              &file.Size,
		SourceModTime:           &file.ModTime,
		Checksum:                file.Checksum,
		Width:                   basicInfo.Width,
		Height:                  basicInfo.Height,
		GPSInfo:                 raw.GPSInfo,
		ExifTags:                raw.Raw,
		Make:                    raw.Make,
		Model:                   raw.Model,
		LensMake:                raw.LensMake,
		LensModel:               raw.LensModel,
		PixelXDimension:         raw.PixelXDimension,
		PixelYDimension:         raw.PixelYDimension,
		Orientation:             raw.Orientation,
		ExposureTimeNumerator:   raw.ExposureTime.Numerator,
		ExposureTimeDenominator: raw.ExposureTime.Denominator,
		ExposureProgram:         raw.ExposureProgram,
		FNumber:                 raw.FNumber,
		ISO:                     raw.ISO,
		FocalLength:             raw.FocalLength,
		FocalLength35mm:         raw.FocalLength35mm,
		Time:                    raw.Time,
		Country:                 raw.Location.Country,
		CountryLong:             raw.Location.CountryLong,
		CountryCode2:            raw.Location.CountryCode2,
		CountryCode3:            raw.Location.CountryCode3,
		Continent:               raw.Location.Continent,
		Region:                  raw.Location.Region,
		SubRegion:               raw.Location.SubRegion,
		Province:                raw.Location.Province,
		ProvinceCode:            raw.Location.ProvinceCode,
		City:                    raw.Location.City,
		Video:                   supportedVideoExtensions[strings.ToLower(file.Ext)],
		Live:                    live,
	}

	return s.db.CreatePhoto(photo)
}

func (s *Service) resolveExif(bucket *db.Bucket, file *db.File) (BasicInfo, ExifHuman, error) {
	var (
		raw       ExifHuman
		basicInfo BasicInfo
		err       error
	)

	basicInfo, err = BasicImageInfo(filepath.Join(bucket.Location, file.Path))
	// If we can't get width, height through vips, we won't handle the file.
	if err != nil {
		return BasicInfo{}, ExifHuman{}, err
	}

	log.Debugf("read exif for:%s", file.Path)
	start := time.Now()
	absPath := filepath.Join(bucket.Location, file.Path)
	raw, err = ReadExifFile(absPath)
	if err != nil {
		log.Error("read file fail:", err)
		return BasicInfo{}, ExifHuman{}, err
	}

	log.Debugf("finish exif for:%s cost:%v", file.Path, time.Since(start))

	return basicInfo, raw, nil
}

func browserSupportExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".jpg", ".jpeg", ".png", ".webp", ".gif", ".bmp", ".ico", ".svg":
		return true
	case ".mp4":
		return true
	}

	return false
}

type TmpImage struct {
	// TODO We return a ReadSeeker rather than a readCloser, will it be a problem?
	io.ReadSeekCloser
	Name    string
	ModTime time.Time
}

// base must be absolute path
// TODO the http file does not closed may leed to file descriptor leak
// TODO all http return file not closed
func GetTmpImage(base string, path string, location string, strategy string, size int) (*TmpImage, error) {
	name := filepath.Base(path)

	var realPath string

	switch location {
	case "same-folder":
		realPath = filepath.Join(base, filepath.Dir(path), fmt.Sprintf("%s.%s.jpg", name, strategy))
	case "tmp-folder":
		if err := os.MkdirAll(filepath.Join(base, ".tmp", strategy, filepath.Dir(path)), os.ModePerm); err != nil {
			// TODO check the dir already exists
			log.Error("create dir fail:", err)
			return nil, err
		}
		realPath = filepath.Join(base, ".tmp", strategy, fmt.Sprintf("%s.%s.jpg", path, strategy))
	default:
		image, err := JPEGPreview(filepath.Join(base, path), size)
		if err != nil {
			return nil, err
		}

		return &TmpImage{
			&rsc{bytes.NewReader(image)},
			name + ".thumbnail.jpg",
			time.Now(),
		}, nil
	}
	err := thumbnailTo(filepath.Join(base, path), realPath, size)
	if err != nil {
		return nil, err
	}
	file, err := os.Open(realPath)
	if err != nil {
		return nil, err
	}
	stat, err := file.Stat()
	if err != nil {
		return nil, err
	}

	return &TmpImage{
		file,
		name + ".thumbnail.jpg",
		stat.ModTime(),
	}, nil
}

// TODO we should implement the WriteTo method like io.NopCloser
type rsc struct {
	*bytes.Reader
}

func (r *rsc) Close() error {
	return nil
}
