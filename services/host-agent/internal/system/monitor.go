// SPDX-License-Identifier: AGPL-3.0-only

package system

import (
	"context"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v3/cpu"
	"github.com/shirou/gopsutil/v3/disk"
	"github.com/shirou/gopsutil/v3/host"
	"github.com/shirou/gopsutil/v3/mem"
)

// Stats represents system resource usage (percentages as integers) and the
// host uptime in seconds.
type Stats struct {
	CPU    int    `json:"cpu"`
	Memory int    `json:"memory"`
	Disk   int    `json:"disk"`
	Uptime uint64 `json:"uptime"`
}

// statsCache holds cached system stats updated in background
var (
	statsCache   *Stats
	statsCacheMu sync.RWMutex
	statsOnce    sync.Once
)

// StartStatsCollector starts background stats collection
// Call this once at startup
func StartStatsCollector(ctx context.Context) {
	statsOnce.Do(func() {
		// Initialize with zeros
		statsCacheMu.Lock()
		statsCache = &Stats{}
		statsCacheMu.Unlock()

		// Start background collector
		go collectStatsLoop(ctx)
	})
}

// collectStatsLoop runs in background and updates cached stats
func collectStatsLoop(ctx context.Context) {
	// Do initial collection immediately
	collectStats()

	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			collectStats()
		}
	}
}

func collectStats() {
	stats := &Stats{}

	// Get CPU usage (1 second sample - this blocks but runs in background)
	cpuPercent, err := cpu.Percent(time.Second, false)
	if err == nil && len(cpuPercent) > 0 {
		stats.CPU = int(math.Round(cpuPercent[0]))
	}

	// Get memory usage
	memStats, err := mem.VirtualMemory()
	if err == nil {
		stats.Memory = int(math.Round(memStats.UsedPercent))
	}

	// Get disk usage for root partition
	diskStats, err := disk.Usage("/")
	if err == nil {
		stats.Disk = int(math.Round(diskStats.UsedPercent))
	}

	statsCacheMu.Lock()
	statsCache = stats
	statsCacheMu.Unlock()
}

// GetStats returns cached system resource usage and the host uptime
// (instant response). Uptime is read live so a cached reading cannot drift.
func GetStats() (*Stats, error) {
	out := &Stats{}
	if up, err := host.Uptime(); err == nil {
		out.Uptime = up
	}

	statsCacheMu.RLock()
	defer statsCacheMu.RUnlock()

	if statsCache != nil {
		out.CPU = statsCache.CPU
		out.Memory = statsCache.Memory
		out.Disk = statsCache.Disk
	}
	return out, nil
}

type StorageStats struct {
	Used       uint64       `json:"used"`
	Total      uint64       `json:"total"`
	Free       uint64       `json:"free"`
	Percentage int          `json:"percentage"`
	Path       string       `json:"path"`
	Stores     []StoreUsage `json:"stores,omitempty"`
}

// StoreUsage is the directory footprint of one storage store, such as the
// podman image store or the data directory. The top-level StorageStats
// describe the root filesystem; each store adds what its own tree occupies.
type StoreUsage struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Used uint64 `json:"used"`
}

// GetStorageStats returns detailed disk storage information: the root
// filesystem, plus a row for each store whose path is set. An empty or
// missing store path skips its row.
func GetStorageStats(dataDir, imageStore string) (*StorageStats, error) {
	diskStats, err := disk.Usage("/")
	if err != nil {
		return nil, fmt.Errorf("failed to get disk usage: %w", err)
	}

	stats := &StorageStats{
		Used:       diskStats.Used,
		Total:      diskStats.Total,
		Free:       diskStats.Free,
		Percentage: int(math.Round(diskStats.UsedPercent)),
		Path:       "/",
	}
	if dataDir != "" {
		stats.Stores = append(stats.Stores, StoreUsage{Name: "data", Path: dataDir, Used: dirSize(dataDir)})
	}
	if imageStore != "" {
		stats.Stores = append(stats.Stores, StoreUsage{Name: "image store", Path: imageStore, Used: dirSize(imageStore)})
	}
	return stats, nil
}

// dirSize sums the sizes of the regular files under path. Unreadable entries
// are skipped rather than failing the walk: a partial number beats a 500.
func dirSize(path string) uint64 {
	var total uint64
	_ = filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if info, err := d.Info(); err == nil && info.Mode().IsRegular() {
			total += uint64(info.Size())
		}
		return nil
	})
	return total
}

// ImageStoreDir returns the local podman image store directory: the rootless
// store under the user home when it exists, otherwise the rootful store.
// It returns "" when neither exists, and the caller omits the row.
func ImageStoreDir() string {
	if home, err := os.UserHomeDir(); err == nil {
		if p := filepath.Join(home, ".local", "share", "containers", "storage"); isDir(p) {
			return p
		}
	}
	if isDir("/var/lib/containers/storage") {
		return "/var/lib/containers/storage"
	}
	return ""
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
