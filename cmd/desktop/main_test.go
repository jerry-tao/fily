//go:build darwin || windows

package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWorkspaceURL(t *testing.T) {
	for addr, want := range map[string]string{
		"51342":           "http://127.0.0.1:51342/",
		"127.0.0.1:51342": "http://127.0.0.1:51342/",
		"0.0.0.0:8000":    "http://127.0.0.1:8000/",
		"192.168.1.20:80": "http://192.168.1.20:80/",
		"[::]:8000":       "http://[::1]:8000/",
		"[::1]:8000":      "http://[::1]:8000/",
	} {
		got, err := workspaceURL(addr)
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
	for _, value := range []string{"", "0", "65536", "example.org:8080", "http://127.0.0.1:8080/", "127.0.0.1:0"} {
		_, err := workspaceURL(value)
		require.Error(t, err)
	}
}
