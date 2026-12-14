//go:build !windows

package fily

import "github.com/fsnotify/fsnotify"

func newWatchSource(_ string) (*watchSource, error) {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	return &watchSource{events: w.Events, errors: w.Errors, close: func() { _ = w.Close() }, perDir: w}, nil
}
