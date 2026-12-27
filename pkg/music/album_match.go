package music

import (
	"path"
	"regexp"
	"strings"

	"github.com/jerry-tao/fily/pkg/scraper"
	"golang.org/x/text/unicode/norm"
)

type LocalAlbumTrack struct {
	TrackID  string `json:"trackId"`
	Title    string `json:"title,omitempty"`
	FileName string `json:"fileName,omitempty"`
}

var spacedTrackPrefix = regexp.MustCompile(`^\d{1,3}\s+`)

func albumTrackTitleKey(title string) string {
	return strings.ToLower(toSimplified(strings.Join(strings.Fields(norm.NFKC.String(title)), " ")))
}

// MatchAlbumTracks returns local track IDs mapped to indexes in the provider's
// track list. Both tracks must have exactly one possible counterpart.
func MatchAlbumTracks(local []LocalAlbumTrack, remote []scraper.TrackEntry) map[string]int {
	byTitle := make(map[string][]int)
	for i, track := range remote {
		if key := albumTrackTitleKey(track.Title); key != "" {
			byTitle[key] = append(byTitle[key], i)
		}
	}

	claims := make(map[int]int)
	proposed := make(map[string]int)
	for _, track := range local {
		stem := strings.TrimSuffix(track.FileName, path.Ext(track.FileName))
		cleaned := cleanSearchTitle(norm.NFKC.String(stem))
		keys := []string{track.Title, stem, cleaned, spacedTrackPrefix.ReplaceAllString(cleaned, "")}
		matches := make(map[int]struct{})
		for _, title := range keys {
			for _, index := range byTitle[albumTrackTitleKey(title)] {
				matches[index] = struct{}{}
			}
		}
		for index := range matches {
			claims[index]++
			if len(matches) == 1 {
				proposed[track.TrackID] = index
			}
		}
	}
	for id, index := range proposed {
		if claims[index] != 1 {
			delete(proposed, id)
		}
	}
	return proposed
}
