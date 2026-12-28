package scraper

import (
	"errors"
	"fmt"
	"time"
)

var (
	// ErrNotFound indicates the provider returned no matching item.
	ErrNotFound = errors.New("scraper: not found")

	// ErrNotConfigured indicates required provider settings (such as a BYOK API key) are missing.
	ErrNotConfigured = errors.New("scraper: provider not configured")

	// ErrUnauthorized indicates the configured API key, token, or PIN was rejected.
	ErrUnauthorized = errors.New("scraper: unauthorized")

	// ErrRateLimited indicates the provider rejected the request due to rate limiting.
	ErrRateLimited = errors.New("scraper: rate limited")

	// ErrUnsupported indicates the provider does not support the requested media kind or operation.
	ErrUnsupported = errors.New("scraper: unsupported")

	// ErrProviderNotFound indicates no provider is registered with the given ID.
	ErrProviderNotFound = errors.New("scraper: provider not found")

	// ErrProviderDisabled indicates a registered provider is disabled in settings.
	ErrProviderDisabled = errors.New("此刮削源已停用")

	// ErrNoAvailableProvider indicates none of the compatible providers could answer.
	ErrNoAvailableProvider = errors.New("没有可用的刮削源")

	// ErrProviderExists indicates a provider with the same ID is already registered.
	ErrProviderExists = errors.New("scraper: provider already registered")
)

// RateLimitError wraps ErrRateLimited with an optional retry delay from the provider.
type RateLimitError struct {
	ProviderID string
	RetryAfter time.Duration
	Err        error
}

func (e *RateLimitError) Error() string {
	if e.RetryAfter > 0 {
		return fmt.Sprintf("scraper(%s): rate limited, retry after %s", e.ProviderID, e.RetryAfter)
	}
	return fmt.Sprintf("scraper(%s): rate limited", e.ProviderID)
}

func (e *RateLimitError) Unwrap() error {
	if e.Err != nil {
		return e.Err
	}
	return ErrRateLimited
}

func (e *RateLimitError) Is(target error) bool {
	return target == ErrRateLimited
}
