package main

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoginAgent(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	exe := filepath.Join(os.Getenv("HOME"), "Apps & Tools", "Fily.app", "Contents", "MacOS", "Fily")
	enabled, err := loginEnabled(exe)
	require.NoError(t, err)
	require.False(t, enabled)
	require.NoError(t, setLogin(exe, true))
	require.NoError(t, setLogin(exe, true))
	path, err := agentPath()
	require.NoError(t, err)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var plist struct {
		Label     string    `xml:"dict>string"`
		Args      []string  `xml:"dict>array>string"`
		RunAtLoad *struct{} `xml:"dict>true"`
	}
	require.NoError(t, xml.Unmarshal(data, &plist))
	require.Equal(t, "com.jerrytao.fily", plist.Label)
	require.Equal(t, []string{exe, "--login"}, plist.Args)
	require.NotNil(t, plist.RunAtLoad)
	enabled, err = loginEnabled(exe)
	require.NoError(t, err)
	require.True(t, enabled)
	require.NoError(t, setLogin(exe, false))
	require.NoError(t, setLogin(exe, false))
	require.NoFileExists(t, path)
}
