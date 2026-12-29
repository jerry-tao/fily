package music

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/stretchr/testify/require"
)

func seedIndexedTrack(t *testing.T, s *Service, b *db.Bucket, add func(string, []byte) int, relPath string, tr Track) {
	t.Helper()
	fileID := add(relPath, []byte("fake"))
	row, err := s.database.GetFile(b.ID, "/"+relPath)
	require.NoError(t, err)
	tr.FileID = fileID
	tr.Bucket = b.Name
	tr.Path = row.Path
	if tr.ID == "" {
		tr.ID = fmt.Sprint(fileID)
	}
	rec := record{
		SourceVersion: "src-v1",
		Tracks:        []Track{tr},
	}
	data, err := json.Marshal(rec)
	require.NoError(t, err)
	require.NoError(t, s.store.Index(row, "stamp-v1", data))
}

func TestCatalogPaginationAndQueries(t *testing.T) {
	s, b, add := setupMusic(t)
	require.NoError(t, s.SetSource(b.ID, true))

	seedIndexedTrack(t, s, b, add, "Jay/Fantasy/01.flac", Track{
		Title: "爱在西元前", Artist: "周杰伦", Album: "范特西", AlbumArtist: "周杰伦",
		Year: "2001", Genre: "Pop", Group: "1 | /Jay/Fantasy | 周杰伦 | 范特西",
		Disc: 1, Number: 1, End: 234, Cover: true,
	})
	seedIndexedTrack(t, s, b, add, "Jay/Fantasy/02.flac", Track{
		Title: "简单爱", Artist: "周杰伦", Album: "范特西", AlbumArtist: "周杰伦",
		Year: "2001", Genre: "Pop", Group: "1 | /Jay/Fantasy | 周杰伦 | 范特西",
		Disc: 1, Number: 2, End: 270, Cover: true,
	})
	seedIndexedTrack(t, s, b, add, "Rock/Classic/01.flac", Track{
		Title: "Bohemian Rhapsody", Artist: "Queen", Album: "A Night at the Opera", AlbumArtist: "Queen",
		Year: "1975", Genre: "Rock", Group: "1 | /Rock/Classic | queen | a night at the opera",
		Disc: 1, Number: 1, End: 355, Cover: false,
	})
	seedIndexedTrack(t, s, b, add, "Unsorted/track.mp3", Track{
		Title: "Unknown Track", Artist: "", Album: "", AlbumArtist: "",
		Year: "", Genre: "", Group: "1 | /Unsorted |  | ",
		Disc: 0, Number: 1, End: 180, Cover: false,
	})

	ctx := context.Background()

	// 1. Summary & facets
	summary, err := s.LibrarySummary(ctx)
	require.NoError(t, err)
	require.Equal(t, 4, summary.TotalTracks)
	require.Equal(t, 3, summary.TotalAlbums)
	require.Equal(t, []string{"Pop", "Rock"}, summary.Genres)
	require.Equal(t, []string{"2001", "1975"}, summary.Years)
	require.Equal(t, []string{"Library"}, summary.Buckets)

	// 2. Albums pagination
	p1, err := s.AlbumsPage(ctx, CatalogQuery{Limit: 2, Offset: 0, Sort: "title"})
	require.NoError(t, err)
	require.Equal(t, 3, p1.Total)
	require.Len(t, p1.Items, 2)
	require.True(t, p1.More)

	p2, err := s.AlbumsPage(ctx, CatalogQuery{Limit: 2, Offset: 2, Sort: "title"})
	require.NoError(t, err)
	require.Len(t, p2.Items, 1)
	require.False(t, p2.More)

	// Review-only albums
	rev, err := s.AlbumsPage(ctx, CatalogQuery{ReviewOnly: true})
	require.NoError(t, err)
	require.Equal(t, 1, rev.Total)
	require.Equal(t, "Unsorted", rev.Items[0].Title)
	require.True(t, rev.Items[0].HasMissingAlbum)
	require.True(t, rev.Items[0].HasMissingArtist)

	// 3. Tracks pagination & group filter
	tp, err := s.TracksPage(ctx, CatalogQuery{Group: "1 | /Jay/Fantasy | 周杰伦 | 范特西", Limit: 1, Offset: 0})
	require.NoError(t, err)
	require.Equal(t, 2, tp.Total)
	require.True(t, tp.More)
	require.Equal(t, "爱在西元前", tp.Items[0].Title)

	// Folder prefix filter
	fp, err := s.TracksPage(ctx, CatalogQuery{Dir: "Library/Jay"})
	require.NoError(t, err)
	require.Equal(t, 2, fp.Total)

	// 4. Folders
	folders, err := s.Folders(ctx)
	require.NoError(t, err)
	require.Len(t, folders, 3)

	// 5. Artists pagination & detail
	ap, err := s.ArtistsPage(ctx, CatalogQuery{Limit: 2, Offset: 0})
	require.NoError(t, err)
	require.Equal(t, 3, ap.Total)
	require.Len(t, ap.Items, 2)
	require.True(t, ap.More)

	ad, err := s.ArtistDetail(ctx, "周杰伦", CatalogQuery{})
	require.NoError(t, err)
	require.Equal(t, "周杰伦", ad.Name)
	require.Len(t, ad.Albums, 1)
	require.Len(t, ad.Tracks, 2)

	// 6. TracksByIDs
	found, err := s.TracksByIDs(ctx, []string{tp.Items[0].ID})
	require.NoError(t, err)
	require.Len(t, found, 1)
	require.Equal(t, "爱在西元前", found[0].Title)
}
