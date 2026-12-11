package main

import (
	"fmt"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/sys/windows/registry"
)

func TestWindowsLoginRegistration(t *testing.T) {
	original := runKey
	runKey = fmt.Sprintf(`Software\Fily-test-%d`, os.Getpid())
	t.Cleanup(func() {
		registry.DeleteKey(registry.CURRENT_USER, runKey)
		runKey = original
	})
	exe := `C:\Apps With Spaces\Fily.exe`
	enabled, err := loginEnabled(exe)
	require.NoError(t, err)
	require.False(t, enabled)
	require.NoError(t, setLogin(exe, true))
	key, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	require.NoError(t, err)
	command, _, err := key.GetStringValue("Fily")
	key.Close()
	require.NoError(t, err)
	require.Equal(t, `"C:\Apps With Spaces\Fily.exe" --login`, command)
	enabled, err = loginEnabled(exe)
	require.NoError(t, err)
	require.True(t, enabled)
	require.NoError(t, setLogin(exe, false))
	require.NoError(t, setLogin(exe, false))
	enabled, err = loginEnabled(exe)
	require.NoError(t, err)
	require.False(t, enabled)
}
