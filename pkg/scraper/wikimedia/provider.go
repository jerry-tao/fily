package wikimedia

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/jerry-tao/fily/pkg/scraper"
	"golang.org/x/net/html"
)

const (
	ProviderID = "wikimedia"
	commonsAPI = "https://commons.wikimedia.org/w/api.php"
	userAgent  = "Fily/1.0 (https://github.com/jerry-tao/fily)"
)

var (
	wikidataID       = regexp.MustCompile(`^Q[1-9][0-9]*$`)
	commonsCCLicense = regexp.MustCompile(`^cc-(by(?:-sa)?)-(1\.0|2\.0|2\.5|3\.0|4\.0)$`)
)

// ArtistResolver resolves an artist name or MusicBrainz artist ID to a Wikidata item.
type ArtistResolver func(ctx context.Context, name, mbid string) (string, error)

type Options struct {
	HTTPClient *http.Client
}

type Provider struct {
	resolve ArtistResolver
	client  *http.Client
}

func New(resolve ArtistResolver, opts ...Options) *Provider {
	client := scraper.NewHTTPClient(15 * time.Second)
	if len(opts) > 0 && opts[0].HTTPClient != nil {
		client = opts[0].HTTPClient
	}
	return &Provider{resolve: resolve, client: client}
}

func (p *Provider) Info() scraper.ProviderInfo {
	return scraper.ProviderInfo{
		Website:      "https://commons.wikimedia.org/",
		ArtworkHosts: []string{"upload.wikimedia.org"},
		ID:           ProviderID, Name: "Wikimedia Commons",
		Description:  "通过 Wikidata 查找艺术家照片，提供 Wikimedia Commons 缩略图与许可信息",
		Kinds:        []scraper.Kind{scraper.KindArtist},
		Capabilities: []scraper.Capability{scraper.CapArtwork},
	}
}

func (p *Provider) Configure(scraper.Config) error { return nil }

func (p *Provider) Test(ctx context.Context) error {
	params := url.Values{"action": {"query"}, "meta": {"siteinfo"}, "siprop": {"general"}, "format": {"json"}}
	return p.getJSON(ctx, commonsAPI, params, &struct{}{})
}

func (p *Provider) LookupArtistPhoto(ctx context.Context, req scraper.LookupRequest) (*scraper.ArtistPhoto, error) {
	item := req.ExternalIDs.Get("wikidata")
	if item == "" && p.resolve != nil {
		var err error
		item, err = p.resolve(ctx, req.Artist, req.ExternalIDs.Get("musicbrainz_artist"))
		if err != nil {
			return nil, err
		}
	}
	if !wikidataID.MatchString(item) {
		return nil, scraper.ErrNotFound
	}
	file, err := p.wikidataArtistImage(ctx, item)
	if err != nil {
		return nil, err
	}
	return p.commonsArtistPhoto(ctx, file)
}

func (p *Provider) getJSON(ctx context.Context, endpoint string, params url.Values, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+params.Encode(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		return json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(dst)
	case http.StatusNotFound:
		return scraper.ErrNotFound
	case http.StatusTooManyRequests, http.StatusServiceUnavailable:
		return &scraper.RateLimitError{ProviderID: ProviderID}
	default:
		return fmt.Errorf("Wikimedia: unexpected status %d", resp.StatusCode)
	}
}

func (p *Provider) wikidataArtistImage(ctx context.Context, item string) (string, error) {
	params := url.Values{"action": {"wbgetclaims"}, "entity": {item}, "property": {"P18"}, "format": {"json"}}
	var response struct {
		Error  *struct{ Code string } `json:"error"`
		Claims json.RawMessage        `json:"claims"`
	}
	if err := p.getJSON(ctx, "https://www.wikidata.org/w/api.php", params, &response); err != nil {
		return "", err
	}
	if response.Error != nil {
		return "", fmt.Errorf("Wikidata: %s", response.Error.Code)
	}
	if len(response.Claims) == 0 || string(response.Claims) == "[]" {
		return "", scraper.ErrNotFound
	}
	var claims map[string][]struct {
		Rank string `json:"rank"`
		Snak struct {
			DataValue struct {
				Value string `json:"value"`
			} `json:"datavalue"`
		} `json:"mainsnak"`
	}
	if err := json.Unmarshal(response.Claims, &claims); err != nil {
		return "", err
	}
	var file string
	for _, claim := range claims["P18"] {
		value := strings.TrimSpace(claim.Snak.DataValue.Value)
		if value == "" || claim.Rank == "deprecated" {
			continue
		}
		if claim.Rank == "preferred" {
			return value, nil
		}
		if file == "" {
			file = value
		}
	}
	if file == "" {
		return "", scraper.ErrNotFound
	}
	return file, nil
}

func (p *Provider) commonsArtistPhoto(ctx context.Context, file string) (*scraper.ArtistPhoto, error) {
	// The Commons API interprets pipes as multiple titles.
	if strings.Contains(file, "|") {
		return nil, scraper.ErrNotFound
	}
	params := url.Values{
		"action": {"query"}, "format": {"json"}, "formatversion": {"2"}, "redirects": {"1"},
		"titles": {"File:" + file}, "prop": {"imageinfo"}, "iiprop": {"url|extmetadata"},
		"iiurlwidth": {"480"}, "iiextmetadatafilter": {"ObjectName|Artist|Attribution|License|LicenseShortName"},
	}
	var response struct {
		Error *struct{ Code string } `json:"error"`
		Query struct {
			Pages []struct {
				Images []struct {
					Thumbnail string                            `json:"thumburl"`
					Source    string                            `json:"descriptionurl"`
					Metadata  map[string]struct{ Value string } `json:"extmetadata"`
				} `json:"imageinfo"`
			} `json:"pages"`
		} `json:"query"`
	}
	if err := p.getJSON(ctx, commonsAPI, params, &response); err != nil {
		return nil, err
	}
	if response.Error != nil {
		return nil, fmt.Errorf("Wikimedia Commons: %s", response.Error.Code)
	}
	for _, page := range response.Query.Pages {
		for _, image := range page.Images {
			if !isWikimediaURL(image.Thumbnail, "upload.wikimedia.org") || !isWikimediaURL(image.Source, "commons.wikimedia.org") {
				continue
			}
			license := creditText(image.Metadata["LicenseShortName"].Value)
			licenseURL, allowed := commonsPhotoLicense(image.Metadata["License"].Value)
			if !allowed || license == "" {
				continue
			}
			author := creditText(image.Metadata["Attribution"].Value)
			if author == "" {
				author = creditText(image.Metadata["Artist"].Value)
			}
			credit := license
			if author != "" {
				credit = author + " · " + license
			} else if licenseURL != "" && licenseURL != "https://creativecommons.org/publicdomain/zero/1.0/" {
				continue
			}
			if title := creditText(image.Metadata["ObjectName"].Value); title != "" {
				credit = title + " · " + credit
			}
			return &scraper.ArtistPhoto{URL: image.Thumbnail, SourceURL: image.Source, Credit: credit, LicenseURL: licenseURL}, nil
		}
	}
	return nil, scraper.ErrNotFound
}

func commonsPhotoLicense(code string) (string, bool) {
	switch code {
	case "pd":
		return "", true
	case "cc-zero":
		return "https://creativecommons.org/publicdomain/zero/1.0/", true
	}
	if match := commonsCCLicense.FindStringSubmatch(code); len(match) != 0 {
		return "https://creativecommons.org/licenses/" + match[1] + "/" + match[2] + "/", true
	}
	return "", false
}

func (p *Provider) DownloadArtistPhoto(ctx context.Context, photo *scraper.ArtistPhoto) ([]byte, error) {
	const maxThumbnailBytes = 3 << 20
	if !isWikimediaURL(photo.URL, "upload.wikimedia.org") {
		return nil, scraper.ErrNotFound
	}
	client := *p.client
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 || !isWikimediaURL(req.URL.String(), "upload.wikimedia.org") {
			return http.ErrUseLastResponse
		}
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, photo.URL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Wikimedia Commons thumbnail: unexpected status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxThumbnailBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxThumbnailBytes {
		return nil, fmt.Errorf("Wikimedia Commons thumbnail exceeds %d bytes", maxThumbnailBytes)
	}
	return data, nil
}

func isWikimediaURL(raw, host string) bool {
	link, err := url.Parse(raw)
	return err == nil && link.Scheme == "https" && link.Host == host && link.User == nil
}

func creditText(markup string) string {
	var text strings.Builder
	tokenizer := html.NewTokenizer(strings.NewReader(markup))
	for {
		switch tokenizer.Next() {
		case html.TextToken:
			text.Write(tokenizer.Text())
		case html.ErrorToken:
			return strings.Join(strings.Fields(text.String()), " ")
		}
	}
}

var _ scraper.ArtistPhotoProvider = (*Provider)(nil)
