package main

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCommandLine(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	root := filepath.Join(t.TempDir(), "unused")
	for _, arg := range []string{"version", "--version", "--help"} {
		require.NoError(t, run(ctx, []string{"--path", root, arg}))
	}
	for _, arg := range []string{"--unknown", "--listen=", "--path=", "invalid"} {
		require.Error(t, run(ctx, []string{"--path", root, arg}))
	}
	require.NoDirExists(t, root)
}
