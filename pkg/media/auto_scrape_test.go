package media

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jerry-tao/fily/pkg/scraper"
	"github.com/stretchr/testify/require"
)

func TestAutoScrapeMatchedAmbiguousAndIncrementalSkip(t *testing.T) {
	s, _ := testService(t)
	s.mu.Lock()
	s.autoPace = 0
	s.mu.Unlock()

	jpegBytes := makeTestJPEG(t)
	s.downloadClient = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			w := httptest.NewRecorder()
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(jpegBytes)
			return w.Result(), nil
		}),
	}

	var duneSearchCount atomic.Int32
	provider := &queryRecordingProvider{
		fakeVideoProvider: fakeVideoProvider{
			id: "tmdb",
			videos: map[string]*scraper.VideoMetadata{
				"movie:27205": {
					ProviderID:    "tmdb",
					Kind:          scraper.KindMovie,
					Title:         "盗梦空间",
					OriginalTitle: "Inception",
					Year:          "2010",
					Plot:          "进入梦境",
					ExternalIDs:   scraper.ExternalIDs{"tmdb": "27205"},
					Artworks:      []scraper.Artwork{{Type: scraper.ArtworkPoster, URL: "https://img.test/p.jpg"}},
				},
				"movie:438631": {
					ProviderID:    "tmdb",
					Kind:          scraper.KindMovie,
					Title:         "沙丘",
					OriginalTitle: "Dune",
					Year:          "2021",
					Plot:          "厄拉科斯星球",
					ExternalIDs:   scraper.ExternalIDs{"tmdb": "438631"},
					Artworks:      []scraper.Artwork{{Type: scraper.ArtworkPoster, URL: "https://img.test/d.jpg"}},
				},
			},
		},
		onQuery: func(q scraper.SearchQuery) []scraper.Candidate {
			switch q.Title {
			case "Inception":
				return []scraper.Candidate{{
					ProviderID:    "tmdb",
					ID:            "27205",
					Kind:          scraper.KindMovie,
					Title:         "盗梦空间",
					OriginalTitle: "Inception",
					Year:          "2010",
				}}
			case "Dune":
				duneSearchCount.Add(1)
				return []scraper.Candidate{
					{ProviderID: "tmdb", ID: "438631", Kind: scraper.KindMovie, Title: "Dune", Year: "2021"},
					{ProviderID: "tmdb", ID: "841", Kind: scraper.KindMovie, Title: "Dune", Year: "1984"},
				}
			default:
				return nil
			}
		},
	}
	reg := scraper.NewRegistry()
	require.NoError(t, reg.Register(provider))
	s.SetScrapers(reg)
	s.SetAutoScrape(true, "zh-CN")

	root := filepath.Join(t.TempDir(), "movies")
	// 1) High-confidence movie (exact title + year) -> auto-matched & NFO written.
	put(t, root, "Inception.2010.1080p.BluRay.mkv", "inception")
	// 2) Ambiguous movie (no year, two Dune remakes) -> held in ambiguous review queue.
	put(t, root, "Dune.1080p.BluRay.mkv", "dune")

	srcID := legacySource(t, s, Source{Name: "Movies", Kind: "movie", Path: root})
	waitScan(t, s, srcID, "", "ready")

	// Wait for auto-scrape pass to finish.
	require.Eventually(t, func() bool {
		q, err := s.ScrapeQueue(context.Background())
		if err != nil || q.Summary.Running {
			return false
		}
		items, err := s.Catalog("movie", "盗梦空间", 0)
		return err == nil && len(items) == 1 && items[0].NFO != "" && q.Summary.Ambiguous == 1
	}, 5*time.Second, 50*time.Millisecond)

	q, err := s.ScrapeQueue(context.Background())
	require.NoError(t, err)
	require.Len(t, q.Items, 1)
	require.Equal(t, ScrapeStatusAmbiguous, q.Items[0].Status)
	require.Len(t, q.Items[0].Candidates, 2)
	duneID := q.Items[0].Item.ID

	// Incremental check: triggering another "missing" pass must NOT re-query Dune
	// because its fingerprint has not changed!
	callsBefore := duneSearchCount.Load()
	require.NoError(t, s.TriggerAutoScrape(context.Background(), "missing"))
	time.Sleep(300 * time.Millisecond)
	require.Equal(t, callsBefore, duneSearchCount.Load(), "ambiguous item with unchanged fingerprint must not be re-scraped")

	// User confirms Dune (2021) from the review queue.
	res, err := s.ConfirmScrapeCandidate(context.Background(), 1, duneID, ConfirmScrapeCandidateRequest{
		ProviderID: "tmdb",
		ID:         "438631",
	})
	require.NoError(t, err)
	require.Equal(t, "沙丘", res.Detail.Item.Title)
	require.NotEmpty(t, res.NFOPath)

	// Queue should now be empty.
	qAfter, err := s.ScrapeQueue(context.Background())
	require.NoError(t, err)
	require.Empty(t, qAfter.Items)
	require.Equal(t, 0, qAfter.Summary.Ambiguous)
}
