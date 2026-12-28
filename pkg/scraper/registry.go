package scraper

import (
	"errors"
	"slices"
	"sort"
	"sync"
)

// Registry manages registered scraper providers, their runtime configuration,
// and lookup by media kind, capability, and user-defined priority order.
type Registry struct {
	mu        sync.RWMutex
	providers map[string]Provider
	disabled  map[string]bool
}

// NewRegistry creates an empty provider registry.
func NewRegistry() *Registry {
	return &Registry{
		providers: make(map[string]Provider),
	}
}

// Register adds a provider to the registry. Its Info().ID must be non-empty and unique.
func (r *Registry) Register(p Provider) error {
	if p == nil {
		return errors.New("scraper: nil provider")
	}
	id := p.Info().ID
	if id == "" {
		return errors.New("scraper: provider ID is required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.providers[id]; exists {
		return ErrProviderExists
	}
	r.providers[id] = p
	return nil
}

// SetDisabled replaces the disabled provider list.
func (r *Registry) SetDisabled(ids []string) {
	disabled := make(map[string]bool, len(ids))
	for _, id := range ids {
		disabled[id] = true
	}
	r.mu.Lock()
	r.disabled = disabled
	r.mu.Unlock()
}

// Get returns the enabled provider registered under id.
func (r *Registry) Get(id string) (Provider, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.disabled[id] {
		return nil, ErrProviderDisabled
	}
	return r.registered(id)
}

// Registered returns the provider for configuration and status reporting.
func (r *Registry) Registered(id string) (Provider, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.registered(id)
}

func (r *Registry) registered(id string) (Provider, error) {
	p, ok := r.providers[id]
	if !ok {
		return nil, ErrProviderNotFound
	}
	return p, nil
}

// Configure applies configuration to the provider registered under id.
func (r *Registry) Configure(id string, cfg Config) error {
	p, err := r.Registered(id)
	if err != nil {
		return err
	}
	return p.Configure(cfg)
}

// List returns descriptors for all registered providers sorted by ID.
func (r *Registry) List() []ProviderInfo {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]ProviderInfo, 0, len(r.providers))
	for _, p := range r.providers {
		info := p.Info()
		info.Disabled = r.disabled[info.ID]
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].ID < out[j].ID
	})
	return out
}

// Resolve returns providers supporting the given kind and capability, ordered
// according to preferredIDs. If preferredIDs is empty, all matching providers
// are returned sorted by ID. Unknown or incompatible IDs in preferredIDs are skipped.
func (r *Registry) Resolve(kind Kind, cap Capability, preferredIDs []string) []Provider {
	r.mu.RLock()
	defer r.mu.RUnlock()

	matches := func(p Provider) bool {
		info := p.Info()
		if r.disabled[info.ID] {
			return false
		}
		if kind != "" && !info.SupportsKind(kind) {
			return false
		}
		if cap != "" && !info.SupportsCapability(cap) {
			return false
		}
		return true
	}

	if len(preferredIDs) > 0 {
		out := make([]Provider, 0, len(preferredIDs))
		seen := make(map[string]bool, len(preferredIDs))
		for _, id := range preferredIDs {
			if seen[id] {
				continue
			}
			p, ok := r.providers[id]
			if !ok || !matches(p) {
				continue
			}
			seen[id] = true
			out = append(out, p)
		}
		return out
	}

	ids := make([]string, 0, len(r.providers))
	for id, p := range r.providers {
		if matches(p) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	out := make([]Provider, 0, len(ids))
	for _, id := range ids {
		out = append(out, r.providers[id])
	}
	return out
}

// Searchers returns matching providers that implement Searcher.
func (r *Registry) Searchers(kind Kind, preferredIDs []string) []Searcher {
	return filterTyped[Searcher](r.Resolve(kind, "", preferredIDs))
}

// VideoProviders returns matching providers that implement VideoMetadataProvider.
func (r *Registry) VideoProviders(kind Kind, preferredIDs []string) []VideoMetadataProvider {
	return filterTyped[VideoMetadataProvider](r.Resolve(kind, CapMetadata, preferredIDs))
}

// MusicProviders returns matching providers that implement MusicMetadataProvider.
func (r *Registry) MusicProviders(kind Kind, preferredIDs []string) []MusicMetadataProvider {
	return filterTyped[MusicMetadataProvider](r.Resolve(kind, CapMetadata, preferredIDs))
}

// ArtworkProviders returns matching providers that implement ArtworkProvider.
func (r *Registry) ArtworkProviders(kind Kind, preferredIDs []string) []ArtworkProvider {
	return filterTyped[ArtworkProvider](r.Resolve(kind, CapArtwork, preferredIDs))
}

// ArtistPhotoProviders returns the registered sources dedicated to artist artwork.
func (r *Registry) ArtistPhotoProviders() []ArtistPhotoProvider {
	return filterTyped[ArtistPhotoProvider](r.Resolve(KindArtist, CapArtwork, nil))
}

// LyricsProviders returns matching providers that implement LyricsProvider.
func (r *Registry) LyricsProviders(preferredIDs []string) []LyricsProvider {
	return filterTyped[LyricsProvider](r.Resolve(KindTrack, CapLyrics, preferredIDs))
}

// FingerprintProviders returns matching providers that implement FingerprintProvider.
func (r *Registry) FingerprintProviders(preferredIDs []string) []FingerprintProvider {
	return filterTyped[FingerprintProvider](r.Resolve(KindTrack, CapFingerprint, preferredIDs))
}

func filterTyped[T Provider](providers []Provider) []T {
	out := make([]T, 0, len(providers))
	for _, p := range providers {
		if typed, ok := p.(T); ok {
			out = append(out, typed)
		}
	}
	return out
}
