package fily

import (
	"fmt"

	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/log"
)

func initAccessPolicy(rootPath string, desktop bool, explicitRoots []string) (*fs.AccessPolicy, error) {
	if len(explicitRoots) > 0 {
		return fs.NewAccessPolicy(fs.AccessPolicyOptions{
			Restricted:      true,
			Roots:           explicitRoots,
			ExcludeDirs:     []string{rootPath},
			BlockSystemDirs: true,
		})
	}
	roots, exists, err := fs.LoadAllowedRoots(rootPath)
	if err != nil {
		return nil, fmt.Errorf("load allowed roots: %w", err)
	}
	if desktop {
		return fs.NewAccessPolicy(fs.AccessPolicyOptions{
			Restricted:      true,
			Roots:           roots,
			ExcludeDirs:     []string{rootPath},
			BlockSystemDirs: true,
		})
	}
	if exists {
		return fs.NewAccessPolicy(fs.AccessPolicyOptions{
			Restricted:      true,
			Roots:           roots,
			ExcludeDirs:     []string{rootPath},
			BlockSystemDirs: true,
		})
	}
	return fs.NewAccessPolicy(fs.AccessPolicyOptions{
		Restricted:      false,
		ExcludeDirs:     []string{rootPath},
		BlockSystemDirs: false,
	})
}

// AllowedRoots returns the active whitelist roots (empty if unrestricted or none configured).
func (s *Service) AllowedRoots() []string {
	if s.policy == nil {
		return nil
	}
	return s.policy.Roots()
}

// ReloadAllowedRoots reloads <dataDir>/allowed-roots.json and applies the
// updated whitelist immediately without restarting the server.
func (s *Service) ReloadAllowedRoots() error {
	if s.policy == nil {
		return nil
	}
	roots, _, err := fs.LoadAllowedRoots(s.root)
	if err != nil {
		return err
	}
	if err := s.policy.SetRoots(roots); err != nil {
		return err
	}
	s.handleBucketReload()
	if s.media != nil {
		if err := s.media.SyncBuckets(); err != nil {
			log.Error("update media sources after whitelist change: ", err)
		}
	}
	return nil
}
