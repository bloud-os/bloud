// SPDX-License-Identifier: AGPL-3.0-only

package system

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/shirou/gopsutil/v3/host"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeSizedFile creates a file of exactly size bytes under dir.
func writeSizedFile(t *testing.T, dir, name string, size int) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, name), make([]byte, size), 0o644))
}

func TestGetStorageStats_BreakdownByStore(t *testing.T) {
	dataDir := t.TempDir()
	imageStore := t.TempDir()
	writeSizedFile(t, dataDir, "bloud.db", 1024)
	writeSizedFile(t, filepath.Join(dataDir, "apps"), "notes", 2048)
	writeSizedFile(t, imageStore, "layer.tar", 4096)

	stats, err := GetStorageStats(dataDir, imageStore)
	require.NoError(t, err)

	// The top level keeps the root filesystem shape.
	assert.NotZero(t, stats.Total)
	assert.Equal(t, "/", stats.Path)

	byName := map[string]StoreUsage{}
	for _, s := range stats.Stores {
		byName[s.Name] = s
	}

	data, ok := byName["data"]
	require.True(t, ok, "the data directory must be a store row")
	assert.Equal(t, uint64(1024+2048), data.Used)
	assert.Equal(t, dataDir, data.Path)

	store, ok := byName["image store"]
	require.True(t, ok, "the image store must be a store row")
	assert.Equal(t, uint64(4096), store.Used)
	assert.Equal(t, imageStore, store.Path)
}

func TestGetStorageStats_MissingStoresAreSkipped(t *testing.T) {
	stats, err := GetStorageStats("", "")
	require.NoError(t, err)
	assert.Empty(t, stats.Stores)
	assert.NotZero(t, stats.Total)
}

func TestImageStoreDir_PrefersTheRootlessStore(t *testing.T) {
	// The rootless store under the user home wins when it exists.
	home := t.TempDir()
	rootless := filepath.Join(home, ".local", "share", "containers", "storage")
	require.NoError(t, os.MkdirAll(rootless, 0o755))
	t.Setenv("HOME", home)
	assert.Equal(t, rootless, ImageStoreDir())
}

func TestGetStats_UptimeReadsHostUptime(t *testing.T) {
	want, err := host.Uptime()
	if err != nil {
		t.Skipf("host uptime unavailable: %v", err)
	}
	stats, err := GetStats()
	require.NoError(t, err)
	assert.NotZero(t, stats.Uptime)
	// The two reads can straddle a second boundary, so allow one second of drift.
	assert.GreaterOrEqual(t, stats.Uptime+1, want)
	assert.GreaterOrEqual(t, want+1, stats.Uptime)
}
