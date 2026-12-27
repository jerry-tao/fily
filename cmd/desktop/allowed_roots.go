//go:build darwin || windows

package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"fyne.io/systray"
	"github.com/jerry-tao/fily/pkg/fily"
	"github.com/jerry-tao/fily/pkg/fs"
)

func sameRootPath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// ensureInitialAllowedRoots guarantees at least one valid host directory is
// authorized before Fily Desktop starts serving. Returns (_, false, nil) if
// the user cancels the initial selection.
func ensureInitialAllowedRoots(dataDir string, labels trayLabels) ([]string, bool, error) {
	existing, _, err := fs.LoadAllowedRoots(dataDir)
	if err != nil {
		return nil, false, err
	}
	var valid []string
	for _, r := range existing {
		if resolved, err := fs.ValidateAllowedRoot(r, []string{dataDir}); err == nil {
			valid = append(valid, resolved)
		}
	}
	if len(valid) > 0 {
		return valid, true, nil
	}

	showInfo(labels.chooseFirstMessage)
	for {
		chosen, ok, err := chooseFolder(labels.chooseFirstTitle)
		if err != nil {
			return nil, false, err
		}
		if !ok {
			return nil, false, nil
		}
		resolved, err := fs.ValidateAllowedRoot(chosen, []string{dataDir})
		if err != nil {
			showError(errors.New(labels.invalidFolder))
			continue
		}
		roots := []string{resolved}
		if err := fs.SaveAllowedRoots(dataDir, roots); err != nil {
			return nil, false, err
		}
		return roots, true, nil
	}
}

func addAllowedRoot(dataDir string, svc *fily.Service, labels trayLabels) ([]string, bool, error) {
	chosen, ok, err := chooseFolder(labels.chooseAddTitle)
	if err != nil || !ok {
		return nil, false, err
	}
	resolved, err := fs.ValidateAllowedRoot(chosen, []string{dataDir})
	if err != nil {
		showError(errors.New(labels.invalidFolder))
		return nil, false, nil
	}
	current := svc.AllowedRoots()
	for _, existing := range current {
		if sameRootPath(existing, resolved) {
			showInfo(labels.alreadyAllowed)
			return current, false, nil
		}
	}
	updated := append(append([]string(nil), current...), resolved)
	if err := fs.SaveAllowedRoots(dataDir, updated); err != nil {
		return nil, false, err
	}
	if err := svc.ReloadAllowedRoots(); err != nil {
		return nil, false, err
	}
	return svc.AllowedRoots(), true, nil
}

func removeAllowedRoot(dataDir string, svc *fily.Service, target string, labels trayLabels) ([]string, bool, error) {
	current := svc.AllowedRoots()
	if len(current) <= 1 {
		showInfo(labels.cannotRemoveLast)
		return current, false, nil
	}
	if !confirmAction(fmt.Sprintf(labels.confirmRemove, target)) {
		return current, false, nil
	}
	updated := make([]string, 0, len(current)-1)
	for _, existing := range current {
		if !sameRootPath(existing, target) {
			updated = append(updated, existing)
		}
	}
	if len(updated) == len(current) {
		return current, false, nil
	}
	if err := fs.SaveAllowedRoots(dataDir, updated); err != nil {
		return nil, false, err
	}
	if err := svc.ReloadAllowedRoots(); err != nil {
		return nil, false, err
	}
	return svc.AllowedRoots(), true, nil
}

type trayRootSlot struct {
	item *systray.MenuItem
	path string
}

type trayRootsMenu struct {
	mu       sync.Mutex
	parent   *systray.MenuItem
	addItem  *systray.MenuItem
	slots    []*trayRootSlot
	removeCh chan string
}

func newTrayRootsMenu(labels trayLabels) *trayRootsMenu {
	parent := systray.AddMenuItem(labels.allowedFolders, "")
	addItem := parent.AddSubMenuItem(labels.addFolder, "")
	return &trayRootsMenu{
		parent:   parent,
		addItem:  addItem,
		removeCh: make(chan string, 4),
	}
}

func (m *trayRootsMenu) sync(roots []string, labels trayLabels) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.parent.SetTitle(labels.allowedFolders)
	m.addItem.SetTitle(labels.addFolder)

	for len(m.slots) < len(roots) {
		item := m.parent.AddSubMenuItem("", labels.removeTooltip)
		slot := &trayRootSlot{item: item}
		m.slots = append(m.slots, slot)
		go func(s *trayRootSlot) {
			for range s.item.ClickedCh {
				m.mu.Lock()
				p := s.path
				m.mu.Unlock()
				if p != "" {
					m.removeCh <- p
				}
			}
		}(slot)
	}
	for i, root := range roots {
		m.slots[i].path = root
		m.slots[i].item.SetTitle(root)
		m.slots[i].item.SetTooltip(labels.removeTooltip)
		m.slots[i].item.Show()
	}
	for i := len(roots); i < len(m.slots); i++ {
		m.slots[i].path = ""
		m.slots[i].item.Hide()
	}
}
