package http

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shirou/gopsutil/v4/disk"
	"github.com/stretchr/testify/require"
)

func TestVisibleDisks(t *testing.T) {
	disks := []Disk{
		{PartitionStat: disk.PartitionStat{Mountpoint: "/", Fstype: "apfs"}, UsageStat: disk.UsageStat{Total: 100, Used: 10, Free: 30}},
		{PartitionStat: disk.PartitionStat{Mountpoint: "/System/Volumes/Data", Opts: []string{"rw", "nobrowse"}}, UsageStat: disk.UsageStat{Total: 100}},
		{PartitionStat: disk.PartitionStat{Mountpoint: "/empty"}},
		{PartitionStat: disk.PartitionStat{Mountpoint: "/backup"}, UsageStat: disk.UsageStat{Total: 200, Used: 125, Free: 70}},
	}
	require.Equal(t, []diskUsage{
		{Mountpoint: "/", Total: 100, Used: 70, Free: 30},
		{Mountpoint: "/backup", Total: 200, Used: 125, Free: 70},
	}, visibleDisks(disks))
}

type countingDisks struct {
	mockImpl
	calls atomic.Int32
}

func (m *countingDisks) DiskInfo() ([]Disk, error) {
	m.calls.Add(1)
	return m.mockImpl.DiskInfo()
}

func TestSystemStatsStream(t *testing.T) {
	for _, end := range []string{"disconnect", "shutdown"} {
		t.Run(end, func(t *testing.T) {
			provider := &countingDisks{mockImpl: mockImpl{disks: []Disk{{
				PartitionStat: disk.PartitionStat{Mountpoint: "/data"},
				UsageStat:     disk.UsageStat{Total: 100, Used: 60, Free: 40},
			}}}}
			api := NewAPIService(provider)
			done := make(chan struct{})
			service := New()
			service.Register("/api/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				defer close(done)
				api.ServeHTTP(w, r)
			}))
			server := httptest.NewUnstartedServer(service.router)
			api.RegisterSystemStats(server.Config)
			server.Start()
			defer server.Close()

			client := server.Client()
			client.Timeout = 8 * time.Second
			resp, err := client.Get(server.URL + "/api/system/stats")
			require.NoError(t, err)
			defer resp.Body.Close()
			require.Equal(t, http.StatusOK, resp.StatusCode)
			require.Equal(t, "text/event-stream", resp.Header.Get("Content-Type"))
			require.Contains(t, resp.Header.Get("Cache-Control"), "no-store")

			reader := bufio.NewReader(resp.Body)
			for i := 0; i < 2; i++ {
				line, err := reader.ReadString('\n')
				require.NoError(t, err)
				require.True(t, strings.HasPrefix(line, "data: "))
				var stats systemStats
				require.NoError(t, json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &stats))
				require.Positive(t, stats.LogicalCPUs)
				require.Equal(t, []diskUsage{{Mountpoint: "/data", Total: 100, Used: 60, Free: 40}}, stats.Disks)
				separator, err := reader.ReadString('\n')
				require.NoError(t, err)
				require.Equal(t, "\n", separator)
			}

			require.EqualValues(t, 1, provider.calls.Load())
			if end == "shutdown" {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				require.NoError(t, server.Config.Shutdown(ctx))
			} else {
				require.NoError(t, resp.Body.Close())
			}
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				t.Fatal("system metrics stream did not stop")
			}
		})
	}
}
