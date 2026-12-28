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
	return s.saveArtistPhoto(ctx, name, name, data, db.MusicArtistPhoto{Kind: "manual"})
}

func (s *Service) DeleteManualArtistPhoto(ctx context.Context, name string) error {
	return s.store.DeleteManualArtistPhoto(ctx, name)
}

func (s *Service) saveArtistPhoto(ctx context.Context, key, name string, data []byte, photo db.MusicArtistPhoto) (*ArtistPhotoView, error) {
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
	saved, err := s.store.SaveArtistPhoto(ctx, key, name, mime, data, photo)
	if err != nil {
		return nil, err
	}
	return artistPhotoView(saved), nil
}

func (s *Service) ArtistPhoto(ctx context.Context, name, mbid string) (*ArtistPhotoView, error) {
	if name == "" || isVariousArtists(name) {
		return nil, nil
	}
	aliases, err := s.store.ArtistPhotoAliases(ctx, name, normalizeArtistKey(name))
	if err != nil {
		return nil, err
	}
	canonical := name
	ids := make(map[string]bool)
	for _, alias := range aliases {
		canonical = alias.CanonicalName
		if id := strings.ToLower(alias.MBID); id != "" {
			ids[id] = true
		}
	}

	if manual, err := s.ManualArtistPhoto(ctx, canonical); manual != nil || err != nil {
		return manual, err
	}
	if canonical != name {
		if manual, err := s.ManualArtistPhoto(ctx, name); manual != nil || err != nil {
			return manual, err
		}
	}
	if mbid == "" && len(ids) == 1 {
		for id := range ids {
			mbid = id
		}
	}
	if mbid == "" && len(ids) > 1 {
		return nil, nil
	}
	mbid = strings.ToLower(mbid)

	key := "name:" + strings.ToLower(canonical)
	if mbid != "" {
		key = "mbid:" + mbid
		if stored, err := s.store.OnlineArtistPhoto(ctx, key, ""); !errors.Is(err, sql.ErrNoRows) {
			if err != nil {
				return nil, err
			}
			return artistPhotoView(stored), nil
		}
	}
	// Reuse photos saved by name before an MBID was available. When the caller
	// has no MBID, also reuse a uniquely matching download made during scraping.
	names := []string{name, canonical}
	for _, alias := range aliases {
		if alias.MBID == "" || strings.EqualFold(alias.MBID, mbid) {
			names = append(names, alias.AliasName)
		}
	}
	seen := make(map[string]bool)
	for _, artist := range names {
		artist = strings.ToLower(artist)
		if seen[artist] {
			continue
		}
		seen[artist] = true
		nameKey := ""
		if mbid != "" {
			nameKey = "name:" + artist
		}
		stored, err := s.store.OnlineArtistPhoto(ctx, nameKey, artist)
		if err == nil {
			return artistPhotoView(stored), nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}
	return s.downloadArtistPhoto(ctx, name, canonical, mbid, key)
}

func (s *Service) downloadArtistPhoto(ctx context.Context, name, canonical, mbid, key string) (*ArtistPhotoView, error) {
	req := scraper.LookupRequest{Kind: scraper.KindArtist, Artist: name}
	if mbid != "" {
		req.ExternalIDs = scraper.ExternalIDs{"musicbrainz_artist": mbid}
	}
	var lastErr error
	for _, provider := range s.scraperRegistry().ArtistPhotoProviders() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		missKey := "artist-photo:" + provider.Info().ID + ":" + key
		_, found, err := s.store.GetScrapeCache(ctx, missKey, time.Now())
		if err != nil {
			return nil, err
		}
		if found {
			continue
		}
		photo, err := provider.LookupArtistPhoto(ctx, req)
		if errors.Is(err, scraper.ErrNotFound) || (err == nil && photo == nil) {
			if err := s.store.PutScrapeCache(ctx, missKey, "artist-photo", []byte("null"), time.Now().Add(12*time.Hour)); err != nil {
				return nil, err
			}
			continue
		}
		if err != nil {
			lastErr = err
			continue
		}
		data, err := provider.DownloadArtistPhoto(ctx, photo)
		if err != nil {
			lastErr = err
			continue
		}
		return s.saveArtistPhoto(ctx, key, canonical, data, db.MusicArtistPhoto{
			Kind: db.OnlineArtistPhotoKind, SourceURL: photo.SourceURL, Credit: photo.Credit, LicenseURL: photo.LicenseURL,
		})
	}
	return nil, lastErr
}

// PrefetchScrapedArtistPhotos fills missing photos for the credits of a selected
// scrape result. Photo lookup failures are independent of the metadata result.
func (s *Service) PrefetchScrapedArtistPhotos(ctx context.Context, albumArtist, artist, mbid string) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	primary := splitAlbumArtists(first(albumArtist, artist))
	seen := make(map[string]bool)
	for _, name := range primary {
		seen[strings.ToLower(name)] = true
		id := ""
		if len(primary) == 1 && !isCompoundArtistName(name) {
			id = mbid
		}
		if ctx.Err() == nil {
			_, _ = s.ArtistPhoto(ctx, name, id)
		}
	}
	for _, name := range splitAlbumArtists(artist) {
		if !seen[strings.ToLower(name)] && ctx.Err() == nil {
			_, _ = s.ArtistPhoto(ctx, name, "")
		}
	}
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
