package scraper

import (
	"errors"
	"net/url"
	"strings"
)

// CheckArtworkURL checks registered artwork hosts against the current provider settings.
// For previews, require a known host so the endpoint cannot fetch arbitrary URLs.
func (r *Registry) CheckArtworkURL(u *url.URL, knownOnly bool) error {
	if u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return errors.New("无效的图片链接")
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	r.mu.RLock()
	defer r.mu.RUnlock()
	for id, provider := range r.providers {
		for _, domain := range provider.Info().ArtworkHosts {
			if host == domain || strings.HasSuffix(host, "."+domain) {
				if r.disabled[id] {
					return ErrProviderDisabled
				}
				if knownOnly && u.Port() != "" {
					return errors.New("图片链接使用了非默认端口")
				}
				return nil
			}
		}
	}
	if knownOnly {
		return errors.New("图片链接不属于已配置的刮削源")
	}
	return nil
}
