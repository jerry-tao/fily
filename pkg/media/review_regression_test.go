package media

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidateOutboundArtworkURLRejectsPrivateAddresses(t *testing.T) {
	for _, blocked := range []string{
		"http://127.0.0.1/poster.jpg",
		"http://localhost:8000/poster.jpg",
		"http://169.254.169.254/latest/meta-data/",
		"http://10.0.0.1/internal.png",
		"http://192.168.1.10/a.jpg",
		"http://[::1]/a.jpg",
		"http://100.64.0.1/a.jpg",
		"file:///etc/passwd",
	} {
		_, err := validateOutboundArtworkURL(blocked)
		require.Error(t, err, "expected SSRF guard to reject %s", blocked)
	}
	u, err := validateOutboundArtworkURL("https://image.tmdb.org/t/p/original/abc.jpg")
	require.NoError(t, err)
	require.Equal(t, "image.tmdb.org", u.Hostname())
}

func TestMixedFolderRescanPreservesShowMetadataWhenOtherShowRemoved(t *testing.T) {
	s, _ := testService(t)
	root := filepath.Join(t.TempDir(), "MixedShows")
	put(t, root, "Alpha Show.S01E01.mkv", "vid")
	put(t, root, "Beta Show.S01E01.mkv", "vid")
	put(t, root, "Alpha Show.tvshow.nfo", `<tvshow><title>Alpha Custom Title</title><year>2024</year></tvshow>`)

	created := legacySource(t, s, Source{Name: "MixedShows", Kind: "show", Path: root})
	src := waitScan(t, s, created, "", "ready")

	shows1, err := s.Catalog("show", "", 0)
	require.NoError(t, err)
	var firstID string
	for _, it := range shows1 {
		if it.Title == "Alpha Custom Title" {
			firstID = it.ID
		}
	}
	require.NotEmpty(t, firstID, "expected Alpha Show to load custom NFO title")

	// Remove Beta Show and rescan
	require.NoError(t, os.Remove(filepath.Join(root, "Beta Show.S01E01.mkv")))
	require.NoError(t, s.Refresh(created))
	waitScan(t, s, created, src.LastScan, "ready")

	shows2, err := s.Catalog("show", "", 0)
	require.NoError(t, err)
	require.Len(t, shows2, 1)
	require.Equal(t, firstID, shows2[0].ID, "show ID must remain stable after sibling show removed")
	require.Equal(t, "Alpha Custom Title", shows2[0].Title, "dedicated sidecar NFO must not be ignored")
}
