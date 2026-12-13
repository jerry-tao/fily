//go:build darwin || windows

package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTrayLanguage(t *testing.T) {
	root := t.TempDir()
	current := trayLocale(root)
	require.Contains(t, trayLanguages, current)
	for range 2 {
		next, err := switchTrayLocale(root, current)
		require.NoError(t, err)
		require.NotEqual(t, current, next)
		require.Equal(t, next, trayLocale(root))
		require.NotEmpty(t, trayLanguages[next].open)
		current = next
	}
}
