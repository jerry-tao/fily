package fily

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	iofs "io/fs"
	"net"
	http2 "net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"

	"github.com/jerry-tao/fily/pkg/audit"
	"github.com/jerry-tao/fily/pkg/cron"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/discovery"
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
	"github.com/jerry-tao/fily/pkg/s3"
	"github.com/jerry-tao/fily/pkg/scraper"
	"github.com/jerry-tao/fily/pkg/scraper/tmdb"
	"github.com/jerry-tao/fily/pkg/scraper/tvmaze"
	"github.com/jerry-tao/fily/pkg/settings"
	"gopkg.in/natefinch/lumberjack.v2"
)

const (
	maxLoggerSize    = 500
	maxLoggerBackups = 3
	maxLoggerAge     = 28
)

// NewService starts the backend. A nil filesystem serves APIs without a workspace.
// Callers that provide a filesystem should put the static export under dist/.
func NewService(root, addr string, spa iofs.FS) (*Service, error) {
	return newService(root, addr, spa, false, nil)
}

// NewServiceWithAllowedRoots starts the backend with explicit host directory
// whitelist roots (e.g. from CLI flags).
func NewServiceWithAllowedRoots(root, addr string, spa iofs.FS, allowedRoots []string) (*Service, error) {
	return newService(root, addr, spa, false, allowedRoots)
}

// NewDesktopService serves the packaged workspace on its saved desktop address
// with host-side directory whitelist enforcement enabled.
func NewDesktopService(root, resources string) (*Service, error) {
	return newService(root, "", os.DirFS(resources), true, nil)
}

func newService(root, addr string, spa iofs.FS, desktop bool, explicitRoots []string) (*Service, error) {
	rootPath, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(rootPath, 0o700); err != nil {
		return nil, err
	}
	policy, err := initAccessPolicy(rootPath, desktop, explicitRoots)
	if err != nil {
		return nil, err
	}
	var staticFS iofs.FS
	if spa != nil {
		staticFS, err = iofs.Sub(spa, "dist")
		if err != nil {
			return nil, err
		}
	}
	output := &lumberjack.Logger{
		Filename:   filepath.Join(rootPath, "logs", "fily.log"),
		MaxSize:    maxLoggerSize, // megabytes
		MaxBackups: maxLoggerBackups,
		MaxAge:     maxLoggerAge, // days
	}
	log.SetOutput(io.MultiWriter(output, os.Stderr))

	log.Debugf("root path: %s", rootPath)
	service := &Service{
		output:  output,
		desktop: desktop,
		root:    rootPath,
		policy:  policy,
		buckets: make(map[int]*bucketWorker),
	}

	if err = service.Start(addr, staticFS); err != nil {
		return nil, err
	}

	return service, nil
}

// Service is a storage service.
type Service struct {
	desktop                            bool
	desktopListener                    *http.DesktopListener
	unavailableAddress                 string
	server                             *http2.Server
	activeEncryptedSyncs               atomic.Int64
	hashAllFiles                       atomic.Bool
	media                              *media.Service
	music                              *music.Service
	scrapers                           *scraper.Registry
	scraperConfigMu                    sync.Mutex
	people                             *people.Service
	photos                             *photos.Service
	root                               string
	policy                             *fs.AccessPolicy
	db                                 db.Database
	auth                               *http.Auth
	bucketMu                           sync.Mutex
	buckets                            map[int]*bucketWorker
	workers, watchers                  sync.WaitGroup
	indexSpec, syncSpec, duplicateSpec string
	duplicateRunning                   bool
	fs                                 fs.IndexedFileSystem
	fileTransfers                      *http.FileTransferManager
	s3Mu                               sync.Mutex
	s3Server                           *http2.Server
	s3Addr, s3CORS, s3ListenAddr       string
	s3Backend                          *s3.Backend
	mdnsMu                             sync.Mutex
	mdns                               *discovery.Announcer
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
	s.auth = http.NewAuth(accounts)
	if needsSetup {
		log.Info("首次使用，请打开 Fily Web 工作空间创建管理员账户。")
		if !s.desktop {
			setupToken := strings.TrimSpace(os.Getenv("FILY_SETUP_TOKEN"))
			if setupToken == "" {
				var raw [16]byte
				if _, randErr := rand.Read(raw[:]); randErr != nil {
					return randErr
				}
				setupToken = hex.EncodeToString(raw[:])
			}
			s.auth.SetSetupToken(setupToken)
			log.Infof("首次初始化一次性密钥 (Setup Token): %s", setupToken)
		}
	}
	if !s.desktop {
		if err := executable.AddLocalTools(filepath.Join(s.root, "binary")); err != nil {
			return err
		}
	}
	cron.Init(filepath.Join(s.root, "logs", "cron"))
	if err := s.configureProfiling(); err != nil {
		return err
	}

	s.scrapers = scraper.NewRegistry()
	music.RegisterScrapers(s.scrapers)
	_ = s.scrapers.Register(tmdb.New())
	_ = s.scrapers.Register(tvmaze.New())

	if err := s.configureScraper(); err != nil {
		log.Error("configure scraper: ", err)
	}
	s.media, err = media.New(s.root, s.db, func(id int) error { return s.queueBucketTask(id, true) }, s.scrapers)
	if err != nil {
		return err
	}
	s.photos = photos.NewService(s.db)
	s.music = music.New(s.root, s.db)
	s.music.SetScrapers(s.scrapers)
	if err := s.configureScraper(); err != nil {
		log.Error("configure scraper: ", err)
	}
	if err := s.music.Start(); err != nil {
		s.media.Close()
		return err
	}
	if err := cron.UpdateTask(&cron.Job{
		Name: "indexMedia", Spec: cron.Midnight, LogLevel: -1,
		Task: func(log.Logger) { s.media.QueueScan() },
	}); err != nil {
		s.music.Close()
		s.media.Close()
		return err
	}
	audit.Init(s.root)
	s.fs = fs.NewFSWithPolicy(s.db, s.hashAllFiles.Load, s.policy)
	if err := s.reloadBuckets(); err != nil {
		s.stopBucketJobs()
		audit.Close()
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

	if err := s.startHTTPServer(addr, staticFS, needsSetup); err != nil {
		s.stopBucketJobs()
		audit.Close()
		s.music.Close()
		s.media.Close()
		return err
	}
	return nil
}

func (s *Service) startHTTPServer(addr string, staticFS iofs.FS, needsSetup bool) error {
	var err error
	httpService := http.New()
	api := http.NewAPIService(http.NewAPIImplWithPolicy(s.db, s.policy))
	api.ActiveEncryptedSyncs = s.activeEncryptedSyncs.Load

	photoService := s.photos
	err = photoService.Start()
	if err != nil {
		return err
	}
	s.people = people.Start(s.root, s.db, photoService.Sources)
	api.RegisterNotifications(s.db)
	api.RegisterDuplicates(s.db, s.detectDuplicates)
	api.RegisterBucketTasks(s.queueBucketTask)
	api.RegisterBackgroundTasks(s.db, func() []http.BackgroundTask {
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
	var listener net.Listener
	if s.desktop {
		s.desktopListener, s.unavailableAddress, err = httpService.ListenDesktop(s.auth, needsSetup)
	} else {
		s.desktopListener, s.unavailableAddress, err = httpService.Listen(s.auth, addr)
	}
	if err != nil {
		return err
	}
	listener = s.desktopListener
	fileTickets := http.NewMediaTicketStore()
	file := http.NewFileServiceWithTickets(s.fs, fileTickets)
	s.fileTransfers = file.Transfers()
	api.RegisterFileTransfers(s.fileTransfers)
	mobileBackup := http.NewMobileBackupService(s.fs, s.db, s.root)
	mobileBackup.CleanupExpired(0)
	_ = cron.UpdateTask(&cron.Job{
		Name:     "cleanupMobileUploads",
		Spec:     "@hourly",
		LogLevel: -1,
		Task:     func(log.Logger) { mobileBackup.CleanupExpired(0) },
	})
	httpService.Register("/api/mobile-backup/", s.auth.ProtectFileAPI(mobileBackup.BackupRoutes()))
	httpService.Register("/api/uploads/", s.auth.ProtectFileAPI(mobileBackup.UploadRoutes()))
	httpService.Register("/api/music/", s.auth.Protect(http.NewMusicAPI(s.music, s.db.Music())))
	httpService.Register("/api/auth/", s.auth.Routes())
	mediaTickets := http.NewMediaTicketStore()
	httpService.Register("/api/files/play/", http.NewFilePlayAPI(file, fileTickets))
	httpService.Register("/api/media/play/", http.NewMediaPlayAPI(s.media, mediaTickets))
	httpService.Register("/api/media/", s.auth.Protect(http.NewMediaAPIWithTickets(s.media, s.bucketIndexing, mediaTickets)))
	httpService.Register("/api/photos/people/", s.auth.Protect(http.NewPeopleAPI(s.people)))
	httpService.Register("/api/photos/", s.auth.Protect(http.NewPhotosAPI(photoService)))
	httpService.RegisterAuditLogs(s.auth, s.root)
	httpService.RegisterFileAPIDocs()
	httpService.Register("/api/", s.auth.ProtectAPI(api))

	httpService.Register("/file/", s.auth.ProtectFileAPI(http.MusicFiles(s.music, file)))
	httpService.RegisterHandler("/webdav/", s.auth.Protect(http.NewWebDAVServer("/webdav", fs.ToWebDAVFileSystem(s.fs))))
	if staticFS != nil {
		httpService.Register("/", http.StaticSiteFS(staticFS))
	}

	s.server = httpService.HTTPServer(listener.Addr().String())
	api.RegisterSystemStats(s.server)
	go func() {
		if err := s.server.Serve(listener); err != nil && !errors.Is(err, http2.ErrServerClosed) {
			log.Error(err)
			os.Exit(1)
		}
	}()

	if err := s.configureS3(); err != nil {
		log.Error("start S3 server: ", err)
	}
	s.startMDNS(listener.Addr().String())

	return nil
}

func (s *Service) startMDNS(listenAddr string) {
	s.stopMDNS()
	announcer, err := discovery.Start(listenAddr)
	if err != nil {
		log.Error("start mDNS announcer: ", err)
		return
	}
	if announcer == nil {
		return
	}
	s.mdnsMu.Lock()
	s.mdns = announcer
	s.mdnsMu.Unlock()
	log.Infof("mDNS service advertised: %s (%s, port %d)", announcer.Instance(), discovery.ServiceType, announcer.Port())
}

func (s *Service) stopMDNS() {
	s.mdnsMu.Lock()
	announcer := s.mdns
	s.mdns = nil
	s.mdnsMu.Unlock()
	if announcer != nil {
		announcer.Stop()
	}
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
		if err := s.configureProfiling(); err != nil {
			log.Error("configure profiling: ", err)
		}
		if len(i) == 0 || i[0] == "S3" {
			if err := s.configureS3(); err != nil {
				log.Error("configure S3 server: ", err)
			}
		}
		if len(i) == 0 || i[0] == "Scraper" {
			if err := s.configureScraper(); err != nil {
				log.Error("configure scraper: ", err)
			}
		}
	}
}

func (s *Service) configureScraper() error {
	s.scraperConfigMu.Lock()
	defer s.scraperConfigMu.Unlock()
	st, err := settings.Get("Scraper")
	if err != nil {
		return nil
	}
	if s.scrapers != nil {
		s.scrapers.SetDisabled(strings.FieldsFunc(st.String("disabled_providers"), func(r rune) bool {
			return r == ',' || unicode.IsSpace(r)
		}))
		_ = s.scrapers.Configure(tmdb.ProviderID, scraper.Config{
			"api_key":  st.String("tmdb_api_key"),
			"language": st.String("tmdb_language"),
		})
	}
	if s.media != nil {
		s.media.SetAutoScrape(st.Bool("auto_scrape_media"), st.String("tmdb_language"))
		s.media.SetSubtitleCredentials(st.String("assrt_token"), st.String("opensubtitles_api_key"))
	}
	if s.music != nil {
		s.music.SetAutoScrape(st.Bool("auto_scrape_music"))
	}
	return scraper.SetProxyURL(st.String("proxy_url"))
}

func (s *Service) configureProfiling() error {
	if s.desktop {
		return nil
	}
	advanced, err := settings.Get("Advanced")
	if err != nil {
		return err
	}
	if !advanced.Bool("pprof_enable") {
		pprof.Stop()
		return nil
	}
	addr := advanced.String("pprof_addr")
	// Older data directories stored an address with no host by default.
	if host, port, err := net.SplitHostPort(addr); err == nil && host == "" {
		addr = net.JoinHostPort("127.0.0.1", port)
	}
	pprof.Start(addr, s.auth.Protect)
	return nil
}

func (s *Service) Address() string {
	if s.desktopListener != nil {
		return s.desktopListener.Addr().String()
	}
	return s.server.Addr
}

// AddressChanged notifies the tray after a desktop listener restart.
func (s *Service) AddressChanged() <-chan struct{} {
	if s.desktopListener == nil {
		return nil
	}
	return s.desktopListener.Changed()
}

// UnavailableAddress is set when the desktop app had to use a temporary local port.
func (s *Service) UnavailableAddress() string { return s.unavailableAddress }

func (s *Service) Stop() error {
	s.stopMDNS()
	s.stopS3()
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
	audit.Close()
	s.output.Close()

	return err
}
