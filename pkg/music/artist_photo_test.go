package music

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"testing"

	"github.com/jerry-tao/fily/pkg/scraper"
	"github.com/jerry-tao/fily/pkg/scraper/musicbrainz"
	"github.com/jerry-tao/fily/pkg/scraper/wikimedia"
	"github.com/stretchr/testify/require"
)

type scrapePhotoProvider struct {
	*wikimedia.Provider
	lookups []string
	image   []byte
}

type scrapeMetadataProvider struct{ *musicbrainz.Provider }

func (p *scrapeMetadataProvider) FetchMusic(_ context.Context, req scraper.LookupRequest) (*scraper.MusicMetadata, error) {
	return &scraper.MusicMetadata{Kind: req.Kind, Title: "Title", Album: "Album", Artist: req.ID, AlbumArtist: req.ID}, nil
}

func (p *scrapePhotoProvider) Info() scraper.ProviderInfo {
	info := p.Provider.Info()
	info.ID = "test-photos"
	return info
}

func (p *scrapePhotoProvider) LookupArtistPhoto(_ context.Context, req scraper.LookupRequest) (*scraper.ArtistPhoto, error) {
	p.lookups = append(p.lookups, req.Artist)
	if req.Artist == "Unavailable" {
		return nil, errors.New("photo provider offline")
	}
	return &scraper.ArtistPhoto{SourceURL: "https://commons.wikimedia.org/wiki/File:Example.png"}, nil
}

func (p *scrapePhotoProvider) DownloadArtistPhoto(context.Context, *scraper.ArtistPhoto) ([]byte, error) {
	return p.image, nil
}

func TestScrapeApplyPrefetchesMissingArtistPhotos(t *testing.T) {
	needsTools(t)
	ctx := t.Context()
	s, bucket, add := setupMusic(t)
	albumID := add("Album/Song.ape", silentAPE())
	manualID := add("Manual.ape", silentAPE())
	offlineID := add("Offline.ape", silentAPE())
	var photo bytes.Buffer
	require.NoError(t, png.Encode(&photo, image.NewRGBA(image.Rect(0, 0, 1, 1))))
	provider := &scrapePhotoProvider{Provider: wikimedia.New(nil), image: photo.Bytes()}
	reg := scraper.NewRegistry()
	require.NoError(t, reg.Register(&scrapeMetadataProvider{Provider: musicbrainz.New()}))
	require.NoError(t, reg.Register(provider))
	s.SetScrapers(reg)
	s.SetAutoScrape(false)
	require.NoError(t, s.SetSource(bucket.ID, true))
	startIndexer(t, s)
	waitIndexed(t, s)
	_, err := s.SaveManualArtistPhoto(ctx, "Manual artist", photo.Bytes())
	require.NoError(t, err)

	rep := Track{ID: fmt.Sprint(albumID), FileID: albumID, Path: "/Album/Song.ape"}
	unit := albumScrapeUnit{rep: rep, tracks: []Track{rep}, isAlbum: true}
	require.NoError(t, s.applyCandidateToAlbum(ctx, 0, unit, musicbrainz.ProviderID, "Album artist", nil, ScrapeStatusMatched, ""))
	require.Equal(t, []string{"Album artist"}, provider.lookups)
	stored, err := s.store.OnlineArtistPhoto(ctx, "name:album artist", "")
	require.NoError(t, err)
	// Adding an MBID on a later scrape must reuse the photo already saved by name.
	got, err := s.ArtistPhoto(ctx, "Album artist", "907cf35c-7630-4c08-8176-2d52a0ddb3f1")
	require.NoError(t, err)
	require.Equal(t, artistPhotoView(stored), got)
	require.NoError(t, s.applyCandidateToTrack(ctx, 0, fmt.Sprint(manualID), musicbrainz.ProviderID, "Manual artist", nil, ScrapeStatusMatched, ""))
	require.Equal(t, []string{"Album artist"}, provider.lookups)
	require.NoError(t, s.applyCandidateToTrack(ctx, 0, fmt.Sprint(offlineID), musicbrainz.ProviderID, "Unavailable", nil, ScrapeStatusMatched, ""))
	require.Equal(t, []string{"Album artist", "Unavailable"}, provider.lookups)
	states, err := s.store.LoadScrapeStates(ctx)
	require.NoError(t, err)
	require.Equal(t, ScrapeStatusMatched, states[fmt.Sprint(offlineID)].Status)
}
