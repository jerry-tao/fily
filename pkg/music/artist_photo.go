package music

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/scraper"
	_ "golang.org/x/image/webp"
)

const MaxArtistPhotoSize = maxCoverSize

type ArtistPhotoView struct {
	URL        string `json:"url"`
	Manual     bool   `json:"manual"`
	SourceURL  string `json:"sourceUrl,omitempty"`
	Credit     string `json:"credit,omitempty"`
	LicenseURL string `json:"licenseUrl,omitempty"`
}

func artistPhotoView(photo db.MusicArtistPhoto) *ArtistPhotoView {
	return &ArtistPhotoView{
		URL:        "/api/music/artist-photo/image?id=" + strconv.Itoa(photo.ID) + "&v=" + photo.Version,
		Manual:     photo.Kind == "manual",
		SourceURL:  photo.SourceURL,
		Credit:     photo.Credit,
		LicenseURL: photo.LicenseURL,
	}
}

func (s *Service) ManualArtistPhoto(ctx context.Context, name string) (*ArtistPhotoView, error) {
	if isVariousArtists(name) {
		return nil, nil
	}
	photo, err := s.store.ManualArtistPhoto(ctx, name)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return artistPhotoView(photo), nil
}

func (s *Service) SaveManualArtistPhoto(ctx context.Context, name string, data []byte) (*ArtistPhotoView, error) {
	if isVariousArtists(name) {
		return nil, errors.New("不能为「多位艺术家」设置照片")
	}
	return s.saveArtistPhoto(ctx, name, data, db.MusicArtistPhoto{Kind: "manual"})
}

func (s *Service) DeleteManualArtistPhoto(ctx context.Context, name string) error {
	return s.store.DeleteManualArtistPhoto(ctx, name)
}

func (s *Service) saveArtistPhoto(ctx context.Context, key string, data []byte, photo db.MusicArtistPhoto) (*ArtistPhotoView, error) {
	if len(data) == 0 || len(data) > MaxArtistPhotoSize {
		return nil, errors.New("图片为空或超过 10 MB")
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width <= 0 || config.Height <= 0 {
		return nil, errors.New("图片无效，仅支持 JPG、PNG 或 WebP")
	}
	if config.Width > 8192 || config.Height > 8192 || config.Width*config.Height > 25000000 {
		return nil, errors.New("图片尺寸过大")
	}
	if _, _, err := image.Decode(bytes.NewReader(data)); err != nil {
		return nil, errors.New("图片文件损坏")
	}
	// The registered decoders are not necessarily limited to the formats we serve.
	mime := http.DetectContentType(data)
	if (format != "jpeg" || mime != "image/jpeg") && (format != "png" || mime != "image/png") &&
		(format != "webp" || mime != "image/webp") {
		return nil, errors.New("图片无效，仅支持 JPG、PNG 或 WebP")
	}
	version := sha256.Sum256(data)
	photo.Version = hex.EncodeToString(version[:])
	saved, err := s.store.SaveArtistPhoto(ctx, key, mime, data, photo)
	if err != nil {
		return nil, err
	}
	return artistPhotoView(saved), nil
}

func (s *Service) ArtistPhoto(ctx context.Context, name, mbid string) (*ArtistPhotoView, error) {
	if isVariousArtists(name) {
		return nil, nil
	}
	if manual, err := s.ManualArtistPhoto(ctx, name); manual != nil || err != nil {
		return manual, err
	}

	key := "name:" + strings.ToLower(name)
	if mbid != "" {
		key = "mbid:" + strings.ToLower(mbid)
	}
	stored, err := s.store.OnlineArtistPhoto(ctx, key)
	if err == nil {
		return artistPhotoView(stored), nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	provider, err := s.scraperRegistry().Get("musicbrainz")
	if err != nil {
		return nil, nil
	}
	lookup, ok := provider.(scraper.ArtistPhotoProvider)
	if !ok {
		return nil, nil
	}
	missKey := "artist-photo:" + key
	if _, found, err := s.store.GetScrapeCache(ctx, missKey, time.Now()); found || err != nil {
		return nil, err
	}

	photo, err := lookup.LookupArtistPhoto(ctx, name, mbid)
	if errors.Is(err, scraper.ErrNotFound) {
		return nil, s.store.PutScrapeCache(ctx, missKey, "artist-photo", []byte("null"), time.Now().Add(12*time.Hour))
	}
	if err != nil || photo == nil {
		return nil, err
	}
	data, err := lookup.DownloadArtistPhoto(ctx, photo)
	if err != nil {
		return nil, err
	}
	return s.saveArtistPhoto(ctx, key, data, db.MusicArtistPhoto{
		Kind: "commons", SourceURL: photo.SourceURL, Credit: photo.Credit, LicenseURL: photo.LicenseURL,
	})
}

func (s *Service) ServeArtistPhoto(w http.ResponseWriter, r *http.Request, id int, version string) error {
	mime, data, err := s.store.ArtistPhotoImage(r.Context(), id, version)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("Content-Type", mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("ETag", `"`+version+`"`)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
	return nil
}
