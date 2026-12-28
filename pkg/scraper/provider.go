package scraper

import "context"

// Provider is the base contract implemented by every metadata, artwork, lyrics,
// or fingerprint scraper provider (e.g. TMDB, TheTVDB, Fanart.tv, MusicBrainz,
// Cover Art Archive, Discogs, iTunes, LRCLIB, Bangumi).
//
// Individual providers only implement the optional capability interfaces below
// that match what they actually support.
type Provider interface {
	// Info returns static metadata describing the provider's ID, supported kinds,
	// capabilities, and BYOK configuration schema.
	Info() ProviderInfo

	// Configure applies runtime configuration (such as user-provided API keys,
	// tokens, or subscriber PINs). Providers that require no credentials should
	// accept an empty or nil Config.
	Configure(cfg Config) error

	// Test verifies connectivity and credentials (used by settings UI health checks).
	Test(ctx context.Context) error
}

// Searcher is implemented by providers that support searching candidates by
// title, tags, or external IDs.
type Searcher interface {
	Provider
	Search(ctx context.Context, query SearchQuery) ([]Candidate, error)
}

// VideoMetadataProvider is implemented by providers that fetch full movie,
// TV show, season, or episode metadata (e.g. TMDB, TheTVDB, TVMaze, Bangumi).
type VideoMetadataProvider interface {
	Provider
	FetchVideo(ctx context.Context, req LookupRequest) (*VideoMetadata, error)
}

// MusicMetadataProvider is implemented by providers that fetch full track,
// album, or artist metadata (e.g. MusicBrainz, Discogs, iTunes, TheAudioDB).
type MusicMetadataProvider interface {
	Provider
	FetchMusic(ctx context.Context, req LookupRequest) (*MusicMetadata, error)
}

// ArtworkProvider is implemented by providers that fetch posters, backdrops,
// logos, album covers, or artist images (e.g. Fanart.tv, Cover Art Archive, TMDB).
type ArtworkProvider interface {
	Provider
	FetchArtwork(ctx context.Context, req LookupRequest) ([]Artwork, error)
}

// ArtistPhotoProvider finds artist photos with attribution and downloads their thumbnails.
type ArtistPhotoProvider interface {
	Provider
	LookupArtistPhoto(ctx context.Context, req LookupRequest) (*ArtistPhoto, error)
	DownloadArtistPhoto(ctx context.Context, photo *ArtistPhoto) ([]byte, error)
}

// LyricsProvider is implemented by providers that fetch synced (.lrc) or plain
// lyrics (e.g. LRCLIB).
type LyricsProvider interface {
	Provider
	FetchLyrics(ctx context.Context, req LookupRequest) (*Lyrics, error)
}

// FingerprintProvider is implemented by providers that identify audio tracks
// from acoustic fingerprints (e.g. AcoustID).
type FingerprintProvider interface {
	Provider
	IdentifyFingerprint(ctx context.Context, query FingerprintQuery) ([]Candidate, error)
}
