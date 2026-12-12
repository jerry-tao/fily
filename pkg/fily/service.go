package fily

import (
	"context"
	"errors"
	"io"
	iofs "io/fs"
	"net"
	http2 "net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"

	"github.com/jerry-tao/fily/pkg/cron"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/eventbus"
	"github.com/jerry-tao/fily/pkg/executable"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/http"
	"github.com/jerry-tao/fily/pkg/log"
	"github.com/jerry-tao/fily/pkg/media"
	"github.com/jerry-tao/fily/pkg/music"
	"github.com/jerry-tao/fily/pkg/people"
	"github.com/jerry-tao/fily/pkg/photos"
	"github.com/jerry-tao/fily/pkg/pprof"
	"github.com/jerry-tao/fily/pkg/settings"
	"gopkg.in/natefinch/lumberjack.v2"
)

const (
	maxLoggerSize    = 500
	maxLoggerBackups = 3
	maxLoggerAge     = 28
)

// Start create a new service and start it.
func NewService(root, addr string, spa iofs.FS) (*Service, error) {
	return newService(root, addr, spa, "")
}

// NewDesktopService serves the packaged workspace and media tools on a free loopback port.
func NewDesktopService(root, resources string) (*Service, error) {
	return newService(root, "127.0.0.1:0", os.DirFS(resources), filepath.Join(resources, "media", "bin"))
}

func newService(root, addr string, spa iofs.FS, desktopBin string) (*Service, error) {
	// Setup log, should be the first thing to do
	// TODO enable os.Stderr only when it in dev
	output := &lumberjack.Logger{
		Filename:   filepath.Join(root, "logs", "fily.log"),
		MaxSize:    maxLoggerSize, // megabytes
		MaxBackups: maxLoggerBackups,
		MaxAge:     maxLoggerAge, // days
	}
	log.SetOutput(io.MultiWriter(output, os.Stderr))

	// Validate the params,
	rootPath, err := filepath.Abs(root)
	if err != nil {
		log.Errorf("Failed to get absolute path of root %v : %v", root, err)
		return nil, err
	}

	log.Debugf("root path: %s", rootPath)

	// validate more about the root path
	// rs, err := os.Stat(rootPath)
	//if err != nil {
	//	log.Errorf("Failed to get stat of root %v : %v", root)
	//	return err
	//}
	//if !rs.IsDir() {
	//	log.Errorf("Root %v is not a directory", root)
	//	return err
	//}
	//rs.Sys()
	//if rs.Mode()&os.ModePerm != os.ModePerm {
	//	log.Errorf("Root %v is not a writable directory %v", root, rs.Mode())
	//	m := rs.Mode()
	//	_ = m
	//	return errors.New("root is not a writable directory")
	//}

	// It's almost won't return error
	staticFS, err := iofs.Sub(spa, "dist")
	if err != nil {
		log.Errorf("failed to create sub filesystem: %v", err)
		return nil, err
	}

	service := &Service{
		output:     output,
		desktopBin: desktopBin,
		root:       rootPath,
		buckets:    make(map[int]*bucketWorker),
	}

	if err = service.Start(addr, staticFS); err != nil {
		return nil, err
	}

	return service, nil
}

// Service is a storage service.
type Service struct {
	desktopBin                         string
	server                             *http2.Server
	activeEncryptedSyncs               atomic.Int64
	hashAllFiles                       atomic.Bool
	media                              *media.Service
	music                              *music.Service
	people                             *people.Service
	photos                             *photos.Service
	root                               string
	db                                 db.Database
	auth                               *http.Auth
	bucketMu                           sync.Mutex
	buckets                            map[int]*bucketWorker
	workers, watchers                  sync.WaitGroup
	indexSpec, syncSpec, duplicateSpec string
	duplicateRunning                   bool
	fs                                 fs.FileSystem
	output                             *lumberjack.Logger
}

func (s *Service) Start(addr string, staticFS iofs.FS) error {
	// Must before other initialization
	err := settings.Initialize(s.root)
	if err != nil {
		return err
	}

	for _, setting := range defaultSettings {
		err = settings.Register(*setting)
		if err != nil {
			return err
		}
	}

	setting, err := settings.Get("General")
	if err != nil {
		return err
	}
	// Change log level first
	logLevel := setting.Int("log_level")
	log.SetLevel(int32(logLevel))

	s.db, err = db.Initialize(s.root)
	if err != nil {
		return err
	}
	accounts := s.db.Accounts()
	needsSetup, err := accounts.NeedsSetup()
	if err != nil {
		return err
	}
	if needsSetup {
		log.Info("首次使用，请打开 Fily Web 工作空间创建管理员账户。")
	}
	s.auth = http.NewAuth(accounts)
	// will cron fail?
	cron.Init(filepath.Join(s.root, "logs", "cron"))
	binary := s.desktopBin
	if binary == "" {
		binary = filepath.Join(s.root, "binary")
	}
	err = executable.Check(binary)
	if err != nil {
		return err
	}

	advancedSetting, err := settings.Get("Advanced")
	if err != nil {
		return err
	}
	if s.desktopBin == "" && advancedSetting.Bool("pprof_enable") {
		// TODO we don't check the addr is valid or not
		paddr := advancedSetting.String("pprof_addr")
		pprof.Start(paddr, s.auth.Protect)
	}

	s.media, err = media.New(s.root, s.db, func(id int) error { return s.queueBucketTask(id, true) })
	if err != nil {
		return err
	}
	s.photos = photos.NewService(s.db)
	s.music = music.New(s.root, s.db)
	if err := s.music.Start(); err != nil {
		s.media.Close()
		return err
	}
	s.fs = fs.NewFSWithHashPolicy(s.db, s.hashAllFiles.Load)
	if err := s.reloadBuckets(); err != nil {
		s.stopBucketJobs()
		s.music.Close()
		s.media.Close()
		return err
	}
	eventbus.Register("bucket.bound", func(args ...interface{}) {
		s.bucketMu.Lock()
		defer s.bucketMu.Unlock()
		if len(args) == 1 {
			id, _ := args[0].(int)
			if w := s.buckets[id]; w != nil {
				w.indexPending, w.syncPending = true, w.syncer != nil
				s.startBucketWorker(id, w)
			}
		}
	})
	eventbus.Register("bucket.change", func(...interface{}) {
		s.handleBucketReload()
		if err := s.media.SyncBuckets(); err != nil {
			log.Error("update media sources: ", err)
		}
	})
	eventbus.Register("settings.update", s.onSettingUpdate())

	if err := s.startHTTPServer(addr, staticFS); err != nil {
		s.stopBucketJobs()
		s.music.Close()
		s.media.Close()
		return err
	}
	return nil
}

func (s *Service) startHTTPServer(addr string, staticFS iofs.FS) error {
	var err error
	httpService := http.New()
	api := http.NewAPIService(http.NewAPIImpl(s.db))
	api.ActiveEncryptedSyncs = s.activeEncryptedSyncs.Load

	photoService := s.photos
	err = photoService.Start()
	if err != nil {
		return err
	}
	var spaHandler http2.Handler = http.NewSPAHandler(http2.FS(staticFS))
	if s.desktopBin != "" {
		spaHandler = http2.FileServerFS(staticFS)
	}
	s.people = people.Start(s.root, s.db, photoService.Sources)
	api.RegisterNotifications(s.db.RecentNotifications)
	api.RegisterDuplicates(s.db, s.detectDuplicates)
	api.RegisterBucketTasks(s.queueBucketTask)
	api.RegisterBackgroundTasks(func() []http.BackgroundTask {
		index, syncTask := s.bucketActivity()
		running, pending := photoService.ScanActivity()
		mediaRunning, mediaPending := s.media.ScanActivity()
		musicRunning, musicPending := s.music.ScanActivity()
		tasks := []http.BackgroundTask{index, syncTask,
			{Name: "indexPhoto", Running: running, Pending: pending},
			{Name: "indexMedia", Running: mediaRunning, Pending: mediaPending},
			{Name: music.ScanTask, Running: musicRunning, Pending: musicPending},
			s.duplicateActivity()}
		for i := range tasks {
			tasks[i].NextRun = cron.NextRun(tasks[i].Name)
		}
		return tasks
	})
	httpService.Register("/api/music/", s.auth.Protect(http.NewMusicAPI(s.music, s.db.Music())))
	httpService.Register("/api/auth/", s.auth.Routes())
	httpService.Register("/api/media/", s.auth.Protect(http.NewMediaAPI(s.media, s.bucketIndexing)))
	httpService.Register("/api/photos/people/", s.auth.Protect(http.NewPeopleAPI(s.people)))
	httpService.Register("/api/photos/", s.auth.Protect(http.NewPhotosAPI(photoService)))
	httpService.Register("/api/", s.auth.Protect(api))

	file := http.NewFileService(s.fs)
	httpService.Register("/file/", s.auth.Protect(http.MusicFiles(s.music, file)))
	httpService.RegisterHandler("/webdav/", s.auth.Protect(http.NewWebDAVServer("/webdav", fs.ToWebDAVFileSystem(s.fs))))
	httpService.Register("/", spaHandler)

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	s.server = httpService.HTTPServer(listener.Addr().String())
	api.RegisterSystemStats(s.server)
	go func() {
		if err := s.server.Serve(listener); err != nil && !errors.Is(err, http2.ErrServerClosed) {
			log.Error(err)
			os.Exit(1)
		}
	}()

	return nil
}

func (s *Service) onSettingUpdate() func(i ...interface{}) {
	return func(i ...interface{}) {
		if len(i) == 0 || i[0] == "General" || i[0] == "Sync" || i[0] == "Duplicates" {
			s.handleBucketReload()
		}
		setting, err := settings.Get("General")
		if err != nil {
			return
		}
		logLevel := setting.Int("log_level")
		log.SetLevel(int32(logLevel))
		as, err := settings.Get("Advanced")
		if err != nil {
			return
		}
		if s.desktopBin == "" && as.Bool("pprof_enable") {
			paddr := as.String("pprof_addr")
			pprof.Start(paddr, s.auth.Protect)
		} else {
			pprof.Stop()
		}
	}
}

func (s *Service) Address() string { return s.server.Addr }

func (s *Service) Stop() error {
	if s.server != nil {
		if err := s.server.Shutdown(context.Background()); err != nil {
			log.Error("stop HTTP server: ", err)
		}
	}
	pprof.Stop()
	if s.people != nil {
		s.people.Stop()
	}
	s.stopBucketJobs()
	if s.music != nil {
		s.music.Close()
	}
	if s.media != nil {
		s.media.Close()
	}
	err := s.db.Close()
	if err != nil {
		log.Error("close db fail:", err)
	}
	s.output.Close()

	return err
}
