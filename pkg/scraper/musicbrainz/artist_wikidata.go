package musicbrainz

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/jerry-tao/fily/pkg/scraper"
)

var (
	artistMBID         = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)
	wikidataArtistPath = regexp.MustCompile(`^/wiki/(Q[1-9][0-9]*)$`)
)

// ResolveArtistWikidata follows a MusicBrainz artist's Wikidata relationship.
func (p *Provider) ResolveArtistWikidata(ctx context.Context, name, id string) (string, error) {
	if id == "" {
		var err error
		id, err = p.unambiguousArtistID(ctx, name)
		if err != nil {
			return "", err
		}
	}
	if !artistMBID.MatchString(id) {
		return "", scraper.ErrNotFound
	}

	var artist struct {
		Relations []struct {
			Type  string `json:"type"`
			Ended bool   `json:"ended"`
			URL   struct {
				Resource string `json:"resource"`
			} `json:"url"`
		} `json:"relations"`
	}
	params := url.Values{"inc": {"url-rels"}, "fmt": {"json"}}
	if err := p.getJSON(ctx, "/artist/"+id, params, &artist); err != nil {
		return "", err
	}
	var item string
	for _, rel := range artist.Relations {
		if rel.Type != "wikidata" || rel.Ended {
			continue
		}
		link, err := url.Parse(rel.URL.Resource)
		if err != nil || (link.Hostname() != "www.wikidata.org" && link.Hostname() != "wikidata.org") {
			continue
		}
		match := wikidataArtistPath.FindStringSubmatch(link.Path)
		if len(match) == 0 {
			continue
		}
		if item != "" && item != match[1] {
			return "", scraper.ErrNotFound
		}
		item = match[1]
	}
	if item == "" {
		return "", scraper.ErrNotFound
	}
	return item, nil
}

func (p *Provider) unambiguousArtistID(ctx context.Context, name string) (string, error) {
	name = cleanTerm(name)
	if name == "" {
		return "", scraper.ErrNotFound
	}
	term := escapeLucene(name)
	artists, err := p.searchArtists(ctx, fmt.Sprintf(`artist:"%[1]s" OR alias:"%[1]s"`, term), "25")
	if err != nil {
		return "", err
	}
	var id string
	for _, artist := range artists {
		matches := strings.EqualFold(strings.TrimSpace(artist.Name), name)
		for _, alias := range artist.Aliases {
			matches = matches || strings.EqualFold(strings.TrimSpace(alias.Name), name)
		}
		if !matches {
			continue
		}
		if id != "" && id != artist.ID {
			return "", scraper.ErrNotFound
		}
		id = artist.ID
	}
	if id == "" || len(artists) == 25 {
		return "", scraper.ErrNotFound
	}
	return id, nil
}
