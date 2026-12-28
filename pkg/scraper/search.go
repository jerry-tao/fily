package scraper

import (
	"context"
	"errors"
)

// SearchFirst tries compatible providers in order and returns the first set of candidates.
// A provider that answers without matches is still available.
func (r *Registry) SearchFirst(ctx context.Context, kind Kind, preferredIDs []string, search func(Searcher) ([]Candidate, error)) ([]Candidate, error) {
	available := false
	for _, provider := range r.Searchers(kind, preferredIDs) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if _, err := r.Get(provider.Info().ID); err != nil {
			continue
		}
		candidates, err := search(provider)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err == nil && len(candidates) != 0 {
			return candidates, nil
		}
		available = available || err == nil || errors.Is(err, ErrNotFound)
	}
	if !available {
		return nil, ErrNoAvailableProvider
	}
	return []Candidate{}, nil
}
