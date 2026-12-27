package media

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseMoviePaths(t *testing.T) {
	cases := []struct {
		name     string
		rel      string
		root     string
		title    string
		altTitle string
		year     int
		extIDs   map[string]string
	}{
		{
			name:  "scene release with dots",
			rel:   "Inception.2010.1080p.BluRay.x264-SPARKS.mkv",
			title: "Inception",
			year:  2010,
		},
		{
			name:  "year in title 1917",
			rel:   "1917.2019.2160p.UHD.BluRay.REMUX.HEVC.Atmos-FGT.mkv",
			title: "1917",
			year:  2019,
		},
		{
			name:  "year in title without release year",
			rel:   "1917.1080p.BluRay.x264.mkv",
			title: "1917",
			year:  0,
		},
		{
			name:  "year in title Blade Runner 2049",
			rel:   "Blade.Runner.2049.2017.2160p.HDR.x265.mkv",
			title: "Blade Runner 2049",
			year:  2017,
		},
		{
			name:  "year in title 2001 A Space Odyssey with parens",
			rel:   "2001 A Space Odyssey (1968)/2001.A.Space.Odyssey.1968.1080p.BluRay.mkv",
			title: "2001 A Space Odyssey",
			year:  1968,
		},
		{
			name:     "bilingual PT release",
			rel:      "流浪地球2.The.Wandering.Earth.II.2023.2160p.WEB-DL.DDP5.1.Atmos.H265-QHstudIo.mkv",
			title:    "流浪地球2",
			altTitle: "The Wandering Earth II",
			year:     2023,
		},
		{
			name:  "chinese site prefix and attached HD suffix",
			rel:   "[电影天堂www.dy2018.com]流浪地球2HD国语中字.mkv",
			title: "流浪地球2",
		},
		{
			name:  "generic filename falls back to parent folder",
			rel:   "Dune.Part.Two.2024.2160p.WEB-DL/movie.mkv",
			title: "Dune Part Two",
			year:  2024,
		},
		{
			name:  "bluray BDMV disc folder",
			rel:   "Oppenheimer (2023) [tmdbid=872585]/BDMV/STREAM/00001.m2ts",
			title: "Oppenheimer",
			year:  2023,
			extIDs: map[string]string{
				"tmdb": "872585",
			},
		},
		{
			name:  "emby jellyfin plex external IDs from dir and file",
			rel:   "Inception (2010) {imdb-tt1375666}/Inception [tmdbid=27205].mkv",
			title: "Inception",
			year:  2010,
			extIDs: map[string]string{
				"imdb": "tt1375666",
				"tmdb": "27205",
			},
		},
		{
			name:  "short imdb bracket tag",
			rel:   "Interstellar (2014) [tt0816692].mkv",
			title: "Interstellar",
			year:  2014,
			extIDs: map[string]string{
				"imdb": "tt0816692",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseMediaPath("movie", tc.rel, tc.root)
			require.Equal(t, tc.title, got.Title)
			require.Equal(t, tc.altTitle, got.AlternateTitle)
			require.Equal(t, tc.year, got.Year)
			if tc.extIDs != nil {
				require.Equal(t, tc.extIDs, got.ExternalIDs)
			}
		})
	}
}

func TestParseEpisodeNumbersAndPaths(t *testing.T) {
	cases := []struct {
		name     string
		rel      string
		title    string
		altTitle string
		season   int
		episode  int
		endEp    int
		extIDs   map[string]string
	}{
		{
			name:    "standard SxxExx",
			rel:     "Breaking Bad/Season 01/Breaking.Bad.S01E02.720p.BluRay.mkv",
			title:   "Breaking Bad",
			season:  1,
			episode: 2,
		},
		{
			name:    "multi episode S01E01E02",
			rel:     "Friends/S01/Friends.S01E01E02.1080p.mkv",
			title:   "Friends",
			season:  1,
			episode: 1,
			endEp:   2,
		},
		{
			name:    "1x02 format",
			rel:     "House/Season 2/House.2x05.HDTV.avi",
			title:   "House",
			season:  2,
			episode: 5,
		},
		{
			name:    "1920x1080 is not 1x02",
			rel:     "Frieren/[Sub] Frieren - 03 [1920x1080].mp4",
			title:   "Frieren",
			season:  1,
			episode: 3,
		},
		{
			name:    "Season word Episode word",
			rel:     "Sherlock/Sherlock Season 01 Episode 03.mkv",
			title:   "Sherlock",
			season:  1,
			episode: 3,
		},
		{
			name:    "chinese season folder and EP03",
			rel:     "三体 (2023)/第一季/EP03.1080p.WEB-DL.mp4",
			title:   "三体",
			season:  1,
			episode: 3,
		},
		{
			name:    "chinese season and episode in filename",
			rel:     "庆余年/庆余年 第2季第12集 4K.mp4",
			title:   "庆余年",
			season:  2,
			episode: 12,
		},
		{
			name:    "chinese numerals episode",
			rel:     "狂飙/第二季/狂飙 第十二集.mkv",
			title:   "狂飙",
			season:  2,
			episode: 12,
		},
		{
			name:    "fansub bracketed anime episode",
			rel:     "Violet Evergarden/[VCB-Studio] Violet Evergarden [01][Ma10p_1080p][x265_flac].mkv",
			title:   "Violet Evergarden",
			season:  1,
			episode: 1,
		},
		{
			name:     "fansub bilingual anime episode",
			rel:      "葬送的芙莉莲/【幻樱字幕组】【4月新番】葬送的芙莉莲 Sousou no Frieren [05][GB_MP4][1920X1080].mp4",
			title:    "葬送的芙莉莲",
			altTitle: "Sousou no Frieren",
			season:   1,
			episode:  5,
		},
		{
			name:    "bracketed title itself like Oshi no Ko",
			rel:     "我推的孩子/【我推的孩子】 - 01v2 [1080p].mkv",
			title:   "我推的孩子",
			season:  1,
			episode: 1,
		},
		{
			name:    "special SP01",
			rel:     "Violet Evergarden/Specials/Violet Evergarden SP01 [1080p].mkv",
			title:   "Violet Evergarden",
			season:  0,
			episode: 1,
		},
		{
			name:    "show folder with tvdb id",
			rel:     "Breaking Bad (2008) [tvdbid=81189]/Season 01/S01E01.mkv",
			title:   "Breaking Bad",
			season:  1,
			episode: 1,
			extIDs:  map[string]string{"tvdb": "81189"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseMediaPath("episode", tc.rel, "")
			require.Equal(t, tc.title, got.Title)
			require.Equal(t, tc.altTitle, got.AlternateTitle)
			require.Equal(t, tc.season, got.Season)
			require.Equal(t, tc.episode, got.Episode)
			require.Equal(t, tc.endEp, got.EndEpisode)
			if tc.extIDs != nil {
				require.Equal(t, tc.extIDs, got.ExternalIDs)
			}
		})
	}
}

func TestSeasonDirClassification(t *testing.T) {
	dedicated := []struct {
		name   string
		season int
	}{
		{"Season 01", 1},
		{"Season 2 (2020)", 2},
		{"S03", 3},
		{"第一季", 1},
		{"第12季", 12},
		{"Specials", 0},
		{"特别篇", 0},
		{"SP", 0},
	}
	for _, tc := range dedicated {
		s, ok := isDedicatedSeasonDir(tc.name)
		require.True(t, ok, tc.name)
		require.Equal(t, tc.season, s, tc.name)
	}

	// Show folder with embedded season must NOT be treated as a dedicated season folder
	// (otherwise showFolder() would climb up to the library root).
	_, ok := isDedicatedSeasonDir("Breaking Bad Season 2")
	require.False(t, ok)
	s, ok := extractSeasonFromDir("Breaking Bad Season 2")
	require.True(t, ok)
	require.Equal(t, 2, s)
}

func TestParseDirectExternalIDQuery(t *testing.T) {
	ids, ok := parseDirectExternalIDQuery("tt1375666")
	require.True(t, ok)
	require.Equal(t, map[string]string{"imdb": "tt1375666"}, ids)

	ids, ok = parseDirectExternalIDQuery("tmdb:27205")
	require.True(t, ok)
	require.Equal(t, map[string]string{"tmdb": "27205"}, ids)

	ids, ok = parseDirectExternalIDQuery("https://www.themoviedb.org/movie/27205-inception")
	require.True(t, ok)
	require.Equal(t, map[string]string{"tmdb": "27205"}, ids)

	ids, ok = parseDirectExternalIDQuery("https://www.imdb.com/title/tt1375666/")
	require.True(t, ok)
	require.Equal(t, map[string]string{"imdb": "tt1375666"}, ids)

	_, ok = parseDirectExternalIDQuery("Inception")
	require.False(t, ok)
}
