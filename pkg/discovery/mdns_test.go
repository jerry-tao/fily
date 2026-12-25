package discovery

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseListenAddr(t *testing.T) {
	tests := []struct {
		name     string
		addr     string
		wantHost string
		wantPort int
		announce bool
		wantErr  bool
	}{
		{
			name:     "loopback ipv4 skipped",
			addr:     "127.0.0.1:8000",
			wantHost: "127.0.0.1",
			wantPort: 8000,
			announce: false,
		},
		{
			name:     "loopback ipv6 skipped",
			addr:     "[::1]:8000",
			wantHost: "::1",
			wantPort: 8000,
			announce: false,
		},
		{
			name:     "localhost skipped",
			addr:     "localhost:8000",
			wantHost: "localhost",
			wantPort: 8000,
			announce: false,
		},
		{
			name:     "wildcard ipv4 announced",
			addr:     "0.0.0.0:8000",
			wantHost: "0.0.0.0",
			wantPort: 8000,
			announce: true,
		},
		{
			name:     "empty host announced",
			addr:     ":8080",
			wantHost: "",
			wantPort: 8080,
			announce: true,
		},
		{
			name:     "wildcard ipv6 announced",
			addr:     "[::]:8000",
			wantHost: "::",
			wantPort: 8000,
			announce: true,
		},
		{
			name:     "specific lan ip announced",
			addr:     "192.168.123.158:8000",
			wantHost: "192.168.123.158",
			wantPort: 8000,
			announce: true,
		},
		{
			name:    "invalid port fails",
			addr:    "0.0.0.0:0",
			wantErr: true,
		},
		{
			name:    "missing port fails",
			addr:    "0.0.0.0",
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			host, port, announce, err := parseListenAddr(tc.addr)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.wantHost, host)
			require.Equal(t, tc.wantPort, port)
			require.Equal(t, tc.announce, announce)
		})
	}
}

func TestStartSkipsLoopback(t *testing.T) {
	announcer, err := Start("127.0.0.1:8000")
	require.NoError(t, err)
	require.Nil(t, announcer)
	// Stopping a nil announcer must be safe.
	announcer.Stop()
}
