package scraper

import (
	"context"
	"strings"
)

// Kind identifies the category of a media or music item being scraped.
type Kind string

const (
	KindMovie   Kind = "movie"
	KindShow    Kind = "show"
	KindSeason  Kind = "season"
	KindEpisode Kind = "episode"

	KindTrack  Kind = "track"
	KindAlbum  Kind = "album"
	KindArtist Kind = "artist"
)

// IsVideo reports whether k represents a video/cinema media kind.
func (k Kind) IsVideo() bool {
	switch k {
	case KindMovie, KindShow, KindSeason, KindEpisode:
		return true
	default:
		return false
	}
}

// IsMusic reports whether k represents a music kind.
func (k Kind) IsMusic() bool {
	switch k {
	case KindTrack, KindAlbum, KindArtist:
		return true
	default:
		return false
	}
}

// Capability describes what kind of data a provider can supply.
type Capability string

const (
	CapMetadata    Capability = "metadata"
	CapArtwork     Capability = "artwork"
	CapLyrics      Capability = "lyrics"
	CapFingerprint Capability = "fingerprint"
)

// ArtworkType categorizes visual assets returned by providers.
type ArtworkType string

const (
	ArtworkPoster   ArtworkType = "poster"
	ArtworkBackdrop ArtworkType = "backdrop"
	ArtworkThumb    ArtworkType = "thumb"
	ArtworkLogo     ArtworkType = "logo"
	ArtworkBanner   ArtworkType = "banner"
	ArtworkClearArt ArtworkType = "clearart"
	ArtworkCover    ArtworkType = "cover"
	ArtworkDisc     ArtworkType = "disc"
	ArtworkArtist   ArtworkType = "artist"
)

// ExternalIDs maps normalized provider keys (e.g. "tmdb", "imdb", "tvdb",
// "bangumi", "musicbrainz", "discogs", "itunes") to their external identifiers.
type ExternalIDs map[string]string

// Get looks up an external ID case-insensitively.
func (ids ExternalIDs) Get(key string) string {
	if len(ids) == 0 {
		return ""
	}
	if v, ok := ids[key]; ok {
		return strings.TrimSpace(v)
	}
	lower := strings.ToLower(key)
	for k, v := range ids {
		if strings.ToLower(k) == lower {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// Config holds per-provider runtime configuration, including BYOK credentials.
type Config map[string]string

// String returns the trimmed value for key, or an empty string if unset.
func (c Config) String(key string) string {
	if len(c) == 0 {
		return ""
	}
	return strings.TrimSpace(c[key])
}

// Has reports whether key is set to a non-empty value.
func (c Config) Has(key string) bool {
	return c.String(key) != ""
}

// ConfigField describes a user-configurable setting for a provider (for UI / settings forms).
type ConfigField struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	Secret      bool   `json:"secret,omitempty"`
	Required    bool   `json:"required,omitempty"`
	Default     string `json:"default,omitempty"`
}

// ProviderInfo describes a registered provider's identity, capabilities, and config schema.
type ProviderInfo struct {
	ID           string        `json:"id"`
	Name         string        `json:"name"`
	Description  string        `json:"description,omitempty"`
	Kinds        []Kind        `json:"kinds"`
	Capabilities []Capability  `json:"capabilities"`
	AuthRequired bool          `json:"authRequired,omitempty"`
	ConfigFields []ConfigField `json:"configFields,omitempty"`
}

// SupportsKind reports whether the provider handles the given media kind.
func (info ProviderInfo) SupportsKind(kind Kind) bool {
	for _, k := range info.Kinds {
		if k == kind {
			return true
		}
	}
	return false
}

// SupportsCapability reports whether the provider declares the given capability.
func (info ProviderInfo) SupportsCapability(cap Capability) bool {
	for _, c := range info.Capabilities {
		if c == cap {
			return true
		}
	}
	return false
}

// SearchQuery specifies parameters for searching candidates in a provider.
type SearchQuery struct {
	Kind        Kind        `json:"kind"`
	Title       string      `json:"title,omitempty"`
	Year        int         `json:"year,omitempty"`
	Language    string      `json:"language,omitempty"`
	ExternalIDs ExternalIDs `json:"externalIds,omitempty"`

	// Video hints (nil means unspecified, since season 0 represents Specials).
	Season  *int `json:"season,omitempty"`
	Episode *int `json:"episode,omitempty"`

	// Music hints.
	Artist      string `json:"artist,omitempty"`
	Album       string `json:"album,omitempty"`
	AlbumArtist string `json:"albumArtist,omitempty"`
	DiscNumber  int    `json:"discNumber,omitempty"`
	TrackNumber int    `json:"trackNumber,omitempty"`
	DurationSec int    `json:"durationSec,omitempty"`
}

// Candidate represents a single search match returned by a provider.
type Candidate struct {
	ProviderID    string      `json:"providerId"`
	ID            string      `json:"id"`
	Kind          Kind        `json:"kind"`
	Title         string      `json:"title"`
	OriginalTitle string      `json:"originalTitle,omitempty"`
	Subtitle      string      `json:"subtitle,omitempty"`
	Year          string      `json:"year,omitempty"`
	Overview      string      `json:"overview,omitempty"`
	PosterURL     string      `json:"posterUrl,omitempty"`
	ExternalIDs   ExternalIDs `json:"externalIds,omitempty"`
	Score         float64     `json:"score,omitempty"`
}

// LookupRequest identifies a specific item when fetching full metadata, artwork, or lyrics.
type LookupRequest struct {
	Kind        Kind        `json:"kind"`
	ID          string      `json:"id,omitempty"`
	ExternalIDs ExternalIDs `json:"externalIds,omitempty"`
	Language    string      `json:"language,omitempty"`

	// Video locators.
	Season  *int `json:"season,omitempty"`
	Episode *int `json:"episode,omitempty"`

	// Music locators (also used by lyrics providers such as LRCLIB).
	Title       string `json:"title,omitempty"`
	Artist      string `json:"artist,omitempty"`
	Album       string `json:"album,omitempty"`
	DurationSec int    `json:"durationSec,omitempty"`
}

// Actor represents a cast member in video metadata.
type Actor struct {
	Name     string `json:"name"`
	Role     string `json:"role,omitempty"`
	ThumbURL string `json:"thumbUrl,omitempty"`
}

// VideoMetadata is the normalized video metadata returned by a provider,
// designed to map cleanly onto media NFO files (movie / tvshow / season / episodedetails).
type VideoMetadata struct {
	ProviderID    string      `json:"providerId"`
	Kind          Kind        `json:"kind"`
	Title         string      `json:"title"`
	OriginalTitle string      `json:"originalTitle,omitempty"`
	Year          string      `json:"year,omitempty"`
	Plot          string      `json:"plot,omitempty"`
	Rating        string      `json:"rating,omitempty"`
	Aired         string      `json:"aired,omitempty"`
	Genres        []string    `json:"genres,omitempty"`
	Directors     []string    `json:"directors,omitempty"`
	Actors        []Actor     `json:"actors,omitempty"`
	Season        *int        `json:"season,omitempty"`
	Episode       *int        `json:"episode,omitempty"`
	EndEpisode    *int        `json:"endEpisode,omitempty"`
	ExternalIDs   ExternalIDs `json:"externalIds,omitempty"`
	Artworks      []Artwork   `json:"artworks,omitempty"`
}

// TrackEntry describes a track inside an album or multi-track CUE release.
type TrackEntry struct {
	Disc        int         `json:"disc,omitempty"`
	Number      int         `json:"number"`
	Title       string      `json:"title"`
	Artist      string      `json:"artist,omitempty"`
	DurationSec int         `json:"durationSec,omitempty"`
	ExternalIDs ExternalIDs `json:"externalIds,omitempty"`
}

// MusicMetadata is the normalized music metadata returned by a provider,
// designed to map cleanly onto music NFO files (<music>) and sidecar assets.
type MusicMetadata struct {
	ProviderID  string       `json:"providerId"`
	Kind        Kind         `json:"kind"`
	Title       string       `json:"title,omitempty"`
	Artist      string       `json:"artist,omitempty"`
	Album       string       `json:"album,omitempty"`
	AlbumArtist string       `json:"albumArtist,omitempty"`
	Year        string       `json:"year,omitempty"`
	ReleaseDate string       `json:"releaseDate,omitempty"`
	Genres      []string     `json:"genres,omitempty"`
	DiscNumber  int          `json:"discNumber,omitempty"`
	DiscTotal   int          `json:"discTotal,omitempty"`
	TrackNumber int          `json:"trackNumber,omitempty"`
	TrackTotal  int          `json:"trackTotal,omitempty"`
	DurationSec int          `json:"durationSec,omitempty"`
	Biography   string       `json:"biography,omitempty"`
	Tracks      []TrackEntry `json:"tracks,omitempty"`
	ExternalIDs ExternalIDs  `json:"externalIds,omitempty"`
	Artworks    []Artwork    `json:"artworks,omitempty"`
}

// Artwork describes a remote image asset that can be downloaded alongside NFO files.
type Artwork struct {
	ProviderID string      `json:"providerId"`
	Type       ArtworkType `json:"type"`
	URL        string      `json:"url"`
	Language   string      `json:"language,omitempty"`
	Width      int         `json:"width,omitempty"`
	Height     int         `json:"height,omitempty"`
}

// Lyrics holds synced (LRC) and/or plain-text lyrics returned by a lyrics provider.
type Lyrics struct {
	ProviderID   string `json:"providerId"`
	Synced       string `json:"synced,omitempty"`
	Plain        string `json:"plain,omitempty"`
	Language     string `json:"language,omitempty"`
	Instrumental bool   `json:"instrumental,omitempty"`
}

// FingerprintQuery holds an audio fingerprint (e.g. Chromaprint) for track identification.
type FingerprintQuery struct {
	Fingerprint string `json:"fingerprint"`
	DurationSec int    `json:"durationSec"`
}

// ArtistAlias represents a localized or alternate name for an artist.
type ArtistAlias struct {
	Name    string `json:"name"`
	Locale  string `json:"locale,omitempty"`
	Primary bool   `json:"primary,omitempty"`
}

// ArtistInfo holds an artist's canonical provider ID, primary name, and aliases.
type ArtistInfo struct {
	ID      string        `json:"id"`
	Name    string        `json:"name"`
	Aliases []ArtistAlias `json:"aliases,omitempty"`
}

// ArtistLookupProvider is optionally implemented by music providers that expose
// stable artist IDs and multi-language alias tables (e.g. MusicBrainz).
type ArtistLookupProvider interface {
	LookupArtist(ctx context.Context, id string) (*ArtistInfo, error)
	SearchArtist(ctx context.Context, name string) (*ArtistInfo, error)
}

// ArtistPhoto identifies the thumbnail and its original source and credit.
type ArtistPhoto struct {
	URL        string
	SourceURL  string
	Credit     string
	LicenseURL string
}

type ArtistPhotoProvider interface {
	LookupArtistPhoto(ctx context.Context, name, id string) (*ArtistPhoto, error)
	DownloadArtistPhoto(ctx context.Context, photo *ArtistPhoto) ([]byte, error)
}
