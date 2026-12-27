package music

import (
	"testing"

	"github.com/jerry-tao/fily/pkg/scraper"
	"github.com/stretchr/testify/require"
)

func TestMatchAlbumTracksUsesTitlesInsteadOfOrder(t *testing.T) {
	local := []LocalAlbumTrack{
		{TrackID: "101", Title: "蓝色的海", FileName: "01 - 蓝色的海.flac"},
		{TrackID: "102", Title: "Untitled", FileName: "02　Quiet Morning.mp3"},
		{TrackID: "103", Title: "Unrelated", FileName: "03.mp3"},
	}
	remote := []scraper.TrackEntry{
		{Number: 1, Title: "quiet morning"},
		{Number: 2, Title: "藍色的海"},
		{Number: 3, Title: "Evening"},
	}
	require.Equal(t, map[string]int{"101": 1, "102": 0}, MatchAlbumTracks(local, remote))
}

func TestMatchAlbumTracksLeavesAmbiguousCandidatesUnmatched(t *testing.T) {
	local := []LocalAlbumTrack{
		{TrackID: "101", Title: "One", FileName: "02 - Two.flac"},
		{TrackID: "102", Title: "Two"},
		{TrackID: "103", Title: "Three"},
		{TrackID: "103.2", Title: "Four"},
		{TrackID: "103.3", Title: "Four"},
		{TrackID: "103.4", Title: "Five"},
	}
	remote := []scraper.TrackEntry{
		{Number: 1, Title: "One"},
		{Number: 2, Title: "Two"},
		{Number: 3, Title: "Three"},
		{Disc: 2, Number: 3, Title: "Three"},
		{Number: 4, Title: "Four"},
		{Number: 5, Title: "Five"},
	}
	require.Equal(t, map[string]int{"103.4": 5}, MatchAlbumTracks(local, remote))
}
