package http

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"runtime"
	"slices"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/mem"
)

type systemStats struct {
	CPUModel    string       `json:"cpuModel"`
	LogicalCPUs int          `json:"logicalCpus"`
	CPUPercent  *float64     `json:"cpuPercent"`
	Memory      *memoryUsage `json:"memory"`
	Disks       []diskUsage  `json:"disks"`
}

type memoryUsage struct {
	Total     uint64 `json:"total"`
	Available uint64 `json:"available"`
}

type diskUsage struct {
	Mountpoint string `json:"mountpoint"`
	Total      uint64 `json:"total"`
	Used       uint64 `json:"used"`
	Free       uint64 `json:"free"`
}

func visibleDisks(disks []Disk) []diskUsage {
	result := make([]diskUsage, 0, len(disks))
	for _, d := range disks {
		p, u := d.PartitionStat, d.UsageStat
		if u.Total == 0 || slices.Contains(p.Opts, "nobrowse") {
			continue
		}
		// APFS reports usage for one volume but shares capacity with its siblings.
		if p.Fstype == "apfs" && u.Free <= u.Total {
			u.Used = u.Total - u.Free
		}
		result = append(result, diskUsage{Mountpoint: p.Mountpoint, Total: u.Total, Used: u.Used, Free: u.Free})
	}
	return result
}

func systemSnapshot(ctx context.Context, model string, disks []diskUsage) systemStats {
	stats := systemStats{CPUModel: model, LogicalCPUs: runtime.NumCPU(), Disks: disks}
	// macOS can return cached aggregate counters. Sample the individual cores instead.
	cores, err := cpu.PercentWithContext(ctx, 500*time.Millisecond, true)
	if err == nil && len(cores) > 0 {
		stats.LogicalCPUs = len(cores)
		var sum float64
		for _, percent := range cores {
			sum += percent
		}
		average := sum / float64(len(cores))
		stats.CPUPercent = &average
	}
	if ctx.Err() != nil {
		return stats
	}
	if m, err := mem.VirtualMemoryWithContext(ctx); err == nil && m.Total > 0 && m.Available <= m.Total {
		stats.Memory = &memoryUsage{Total: m.Total, Available: m.Available}
	}
	return stats
}

// RegisterSystemStats ties long-lived streams to both the viewer and server shutdown.
func (s *APIService) RegisterSystemStats(server *http.Server) {
	shutdown := make(chan struct{})
	server.RegisterOnShutdown(func() { close(shutdown) })
	s.router.HandleFunc("/system/stats", func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "private, no-store, no-transform")
		w.Header().Set("X-Accel-Buffering", "no")
		controller := http.NewResponseController(w)

		var model string
		if info, err := cpu.InfoWithContext(ctx); err == nil && len(info) > 0 {
			model = info[0].ModelName
		}
		// Enumerating volumes can wake idle disks. Take one snapshot per
		// open dialog while streaming CPU and memory readings as before.
		var disks []diskUsage
		if volumes, err := s.impl.DiskInfo(); err == nil {
			disks = visibleDisks(volumes)
		}
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			data, err := json.Marshal(systemSnapshot(ctx, model, disks))
			if err != nil || ctx.Err() != nil {
				return
			}
			if _, err := fmt.Fprintf(w, "data: %s\n\n", data); err != nil || controller.Flush() != nil {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-shutdown:
				return
			case <-ticker.C:
			}
		}
	}).Methods(http.MethodGet)
}
