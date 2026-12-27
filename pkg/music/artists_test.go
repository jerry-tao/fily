package music

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/scraper"
	"github.com/jerry-tao/fily/pkg/scraper/musicbrainz"
	"github.com/stretchr/testify/require"
)

func TestNormalizeArtistKeyAndSimplified(t *testing.T) {
	cases := [][2]string{
		{"鄧麗君", "邓丽君"},
		{"周杰倫", "周杰伦"},
		{"H.O.T.", "H.O.T"},
		{"Teresa  Teng", "teresa teng"},
		{"Girls' Generation", "girls generation"},
		{"少女時代", "少女时代"},
	}
	for _, pair := range cases {
		ka := normalizeArtistKey(pair[0])
		kb := normalizeArtistKey(pair[1])
		if ka == "" || ka != kb {
			t.Fatalf("normalizeArtistKey(%q)=%q != normalizeArtistKey(%q)=%q", pair[0], ka, pair[1], kb)
		}
	}
}

func TestArtistMergeUnmergeAndTransitive(t *testing.T) {
	database, err := db.Initialize(":memory:")
	if err != nil {
		t.Fatalf("db.Initialize: %v", err)
	}
	defer database.Close()

	s := New(t.TempDir(), database)
	ctx := context.Background()

	// Step 1: manual merge Teresa Teng -> 鄧麗君
	res, err := s.MergeArtists(ctx, 1, MergeArtistsRequest{
		CanonicalName: "鄧麗君",
		Aliases:       []string{"Teresa Teng", "鄧麗君"},
	})
	if err != nil || res.Merged != 2 {
		t.Fatalf("MergeArtists 1 failed: err=%v res=%+v", err, res)
	}

	// Step 2: transitive merge 鄧麗君 -> 邓丽君 (re-points Teresa Teng as well)
	res, err = s.MergeArtists(ctx, 1, MergeArtistsRequest{
		CanonicalName: "邓丽君",
		Aliases:       []string{"鄧麗君", "テレサ・テン"},
	})
	if err != nil {
		t.Fatalf("MergeArtists 2 failed: %v", err)
	}

	groups, err := s.ArtistAliasGroups(ctx)
	if err != nil || len(groups) != 1 || groups[0].CanonicalName != "邓丽君" {
		t.Fatalf("expected 1 canonical group 邓丽君, got err=%v groups=%+v", err, groups)
	}
	if len(groups[0].Aliases) != 3 {
		t.Fatalf("expected 3 aliases under 邓丽君, got %+v", groups[0].Aliases)
	}

	// Step 3: MusicBrainz auto-sync must NOT overwrite manual canonical name.
	err = s.store.UpsertArtistAliases(ctx, []db.MusicArtistAlias{{
		AliasKey:      normalizeArtistKey("Teresa Teng"),
		AliasName:     "Teresa Teng",
		CanonicalName: "Teresa Teng Official",
		MBID:          "mbid-teresa",
		Source:        "musicbrainz",
		UpdatedAt:     "2026-12-27T00:00:00Z",
	}})
	if err != nil {
		t.Fatalf("UpsertArtistAliases mbid: %v", err)
	}
	aliases, err := s.store.ListArtistAliases(ctx)
	if err != nil {
		t.Fatalf("ListArtistAliases: %v", err)
	}
	for _, a := range aliases {
		if a.AliasKey == normalizeArtistKey("Teresa Teng") {
			if a.CanonicalName != "邓丽君" || a.Source != "manual" {
				t.Fatalf("manual alias was overwritten by musicbrainz: %+v", a)
			}
			if a.MBID != "mbid-teresa" {
				t.Fatalf("expected empty MBID to be filled, got %+v", a)
			}
		}
	}

	// Step 4: unmerge single alias, then whole group
	if err := s.UnmergeArtist(ctx, UnmergeArtistRequest{AliasKey: normalizeArtistKey("テレサ・テン")}); err != nil {
		t.Fatalf("UnmergeArtist single: %v", err)
	}
	groups, _ = s.ArtistAliasGroups(ctx)
	if len(groups) != 1 || len(groups[0].Aliases) != 2 {
		t.Fatalf("expected 2 aliases left, got %+v", groups)
	}
	if err := s.UnmergeArtist(ctx, UnmergeArtistRequest{CanonicalName: "邓丽君"}); err != nil {
		t.Fatalf("UnmergeArtist group: %v", err)
	}
	groups, _ = s.ArtistAliasGroups(ctx)
	if len(groups) != 0 {
		t.Fatalf("expected 0 groups after unmerge, got %+v", groups)
	}
}

func TestLibraryResolvesArtistAliases(t *testing.T) {
	s, bucket, add := setupMusic(t)
	ctx := context.Background()
	require.NoError(t, s.store.SetBucketSource(bucket.ID, true))

	for _, track := range []Track{
		{Path: "/simplified.flac", AlbumArtist: "陈奕迅", Artist: "陈奕迅"},
		{Path: "/traditional.flac", AlbumArtist: "陳奕迅", Artist: "陳奕迅"},
		{Path: "/collaboration.flac", AlbumArtist: "陳奕迅&謝霆鋒", Artist: "陳奕迅。"},
	} {
		track.FileID = add(track.Path[1:], nil)
		file, err := s.database.GetFileByID(track.FileID)
		require.NoError(t, err)
		track.Group = track.Path
		data, err := json.Marshal(record{Tracks: []Track{track}, SourceVersion: "source"})
		require.NoError(t, err)
		require.NoError(t, s.store.Index(file, "indexed", data))
	}

	before, err := s.Library(ctx)
	require.NoError(t, err)
	require.Len(t, before.Tracks, 3)
	require.Empty(t, before.ResolvedArtistNames)
	suggestions, err := s.ArtistMergeSuggestions(ctx)
	require.NoError(t, err)
	require.Len(t, suggestions, 1)
	require.Equal(t, "陈奕迅", suggestions[0].SuggestedCanonical)

	result, err := s.MergeArtists(ctx, 1, MergeArtistsRequest{
		CanonicalName: "陈奕迅",
		Aliases:       []string{"陈奕迅", "陳奕迅"},
	})
	require.NoError(t, err)
	require.Equal(t, 1, result.Merged)
	merged, err := s.Library(ctx)
	require.NoError(t, err)
	require.Equal(t, map[string]string{"陳奕迅": "陈奕迅", "陳奕迅。": "陈奕迅"}, merged.ResolvedArtistNames)
	require.Equal(t, before.Tracks, merged.Tracks)
	suggestions, err = s.ArtistMergeSuggestions(ctx)
	require.NoError(t, err)
	require.Empty(t, suggestions)

	require.NoError(t, s.UnmergeArtist(ctx, UnmergeArtistRequest{CanonicalName: "陈奕迅"}))
	lib, err := s.Library(ctx)
	require.NoError(t, err)
	require.Empty(t, lib.ResolvedArtistNames)
	suggestions, err = s.ArtistMergeSuggestions(ctx)
	require.NoError(t, err)
	require.Len(t, suggestions, 1)
}

func TestMusicBrainzLookupArtistAndSync(t *testing.T) {
	client := mockHTTPClient(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/artist":
			w.Write([]byte(`{"artists":[{"id":"mb-teresa-1","name":"鄧麗君","score":100}]}`))
		case "/artist/mb-teresa-1":
			w.Write([]byte(`{
				"id":"mb-teresa-1",
				"name":"鄧麗君",
				"aliases":[
					{"name":"邓丽君","locale":"zh_Hans","primary":true},
					{"name":"Teresa Teng","locale":"en","primary":true},
					{"name":"テレサ・テン","locale":"ja","primary":true}
				]
			}`))
		default:
			http.NotFound(w, r)
		}
	})

	database, err := db.Initialize(":memory:")
	if err != nil {
		t.Fatalf("db.Initialize: %v", err)
	}
	defer database.Close()

	s := New(t.TempDir(), database)
	reg := scraper.NewRegistry()
	if err := reg.Register(musicbrainz.New(musicbrainz.Options{BaseURL: "https://mock.mb", HTTPClient: client, MinInterval: 0})); err != nil {
		t.Fatalf("register: %v", err)
	}
	s.SetScrapers(reg)

	ctx := context.Background()
	res, err := s.EnrichArtistsFromMusicBrainz(ctx, EnrichArtistsMBRequest{
		Artists: []string{"Teresa Teng"},
	})
	if err != nil {
		t.Fatalf("EnrichArtistsFromMusicBrainz: %v", err)
	}
	if res.Queried != 1 || res.Matched != 1 {
		t.Fatalf("unexpected enrich result: %+v", res)
	}
	if len(res.Groups) != 1 || res.Groups[0].CanonicalName != "邓丽君" || res.Groups[0].MBID != "mb-teresa-1" {
		t.Fatalf("expected canonical 邓丽君 with mb-teresa-1, got %+v", res.Groups)
	}
	aliasMap := buildAliasMap(res.Groups[0].Aliases)
	for _, variant := range []string{"邓丽君", "鄧麗君", "Teresa Teng", "テレサ・テン"} {
		if got := resolveArtistWithAliases(variant, aliasMap); got != "邓丽君" {
			t.Fatalf("resolveArtistWithAliases(%q) = %q, want 邓丽君", variant, got)
		}
	}
}

func TestArtistMergeSuggestionsLogic(t *testing.T) {
	// Verify pickPreferredCanonical chooses Simplified Chinese over Traditional
	stats := []ArtistStat{
		{Name: "鄧麗君", TrackCount: 50, AlbumCount: 5},
		{Name: "邓丽君", TrackCount: 10, AlbumCount: 1},
		{Name: "Teresa Teng", TrackCount: 5, AlbumCount: 1},
	}
	if got := pickPreferredCanonical(stats, "邓丽君"); got != "邓丽君" {
		t.Fatalf("pickPreferredCanonical = %q, want 邓丽君", got)
	}
	if !isGenericArtistDir("Various Artists") || !isGenericArtistDir("合集") || isGenericArtistDir("邓丽君") {
		t.Fatalf("isGenericArtistDir mismatch")
	}
}
