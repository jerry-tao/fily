package fily

import (
	"context"
	"errors"
	"net"
	http2 "net/http"
	"strings"
	"time"

	"github.com/jerry-tao/fily/pkg/cron"
	"github.com/jerry-tao/fily/pkg/log"
	"github.com/jerry-tao/fily/pkg/s3"
	"github.com/jerry-tao/fily/pkg/settings"
)

const (
	s3CleanupJobName = "cleanupS3Multipart"
	s3UploadTTL      = 24 * time.Hour
)

func (s *Service) configureS3() error {
	s.s3Mu.Lock()
	defer s.s3Mu.Unlock()

	cfg, err := settings.Get("S3")
	if err != nil {
		return err
	}
	enabled := cfg.Bool("enabled")
	addr := strings.TrimSpace(cfg.String("listen_addr"))
	corsOrigins := strings.TrimSpace(cfg.String("cors_origins"))

	if !enabled || addr == "" {
		s.stopS3Locked()
		return nil
	}

	if s.s3Server != nil && s.s3Addr == addr && s.s3CORS == corsOrigins {
		return nil
	}
	s.stopS3Locked()

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}

	s3Handler := s3.NewServer(s.db, s.fs, s.fileTransfers, s3.Config{
		CORSOrigins: corsOrigins,
	})
	srv := &http2.Server{
		Addr:              listener.Addr().String(),
		Handler:           s3Handler,
		ReadTimeout:       time.Hour,
		ReadHeaderTimeout: time.Minute,
	}

	s.s3Server = srv
	s.s3Addr = addr
	s.s3CORS = corsOrigins
	s.s3ListenAddr = listener.Addr().String()
	s.s3Backend = s3Handler.Backend()

	if err := cron.UpdateTask(&cron.Job{
		Name:     s3CleanupJobName,
		Spec:     cron.Midnight,
		LogLevel: -1,
		Task: func(log.Logger) {
			s.s3Mu.Lock()
			backend := s.s3Backend
			s.s3Mu.Unlock()
			if backend != nil {
				backend.CleanupExpired(s3UploadTTL)
			}
		},
	}); err != nil {
		log.Error("schedule s3 multipart cleanup: ", err)
	}

	log.Info("S3 server listening on", listener.Addr().String())
	go func() {
		if err := srv.Serve(listener); err != nil && !errors.Is(err, http2.ErrServerClosed) {
			log.Error("S3 server stopped unexpectedly: ", err)
		}
	}()
	return nil
}

func (s *Service) stopS3() {
	s.s3Mu.Lock()
	defer s.s3Mu.Unlock()
	s.stopS3Locked()
}

func (s *Service) stopS3Locked() {
	if s.s3Server != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := s.s3Server.Shutdown(ctx); err != nil {
			log.Error("stop S3 server: ", err)
		}
		s.s3Server = nil
		s.s3Addr = ""
		s.s3CORS = ""
		s.s3ListenAddr = ""
		s.s3Backend = nil
	}
}

// S3Address returns the active S3 listen address, or empty if S3 is disabled.
func (s *Service) S3Address() string {
	s.s3Mu.Lock()
	defer s.s3Mu.Unlock()
	return s.s3ListenAddr
}
