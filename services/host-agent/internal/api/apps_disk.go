// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"

	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/shirou/gopsutil/v3/disk"
)

// The install disk check: the size estimate against the free space minus a
// safety floor, and the two readers the check needs. The estimate path is
// shared with the catalog read, so the number the card shows and the number
// the check refuses on are one number.

// SetFreeBytes replaces the free-space reader the install check uses.
func (m *appsModule) SetFreeBytes(fn func() (uint64, error)) {
	m.freeBytes = fn
}

// installSpaceFloorBytes is the free space the install check keeps aside:
// an install whose estimate exceeds free space minus this floor is refused,
// so a full disk never takes the host down with it.
const installSpaceFloorBytes = 1 << 30 // 1 GiB

// estimateSizeMB returns the app's install size estimate: the declared
// estimatedSizeMB, or the summed size of its locally present images when no
// declaration exists. 0 means "unknown". The catalog read and the install
// disk check share this one path.
func (m *appsModule) estimateSizeMB(ctx context.Context, app *catalog.App) int {
	if app.EstimatedSizeMB > 0 || len(app.Containers) == 0 || m.imageSizeResolver == nil {
		return app.EstimatedSizeMB
	}
	var total int64
	seen := make(map[string]bool, len(app.Containers))
	for _, def := range app.Containers {
		if seen[def.Image] {
			continue // shared images (e.g. server+worker) pull once
		}
		seen[def.Image] = true
		if size, ok := m.imageSizeResolver(ctx, def.Image); ok {
			total += size
		}
	}
	if total > 0 {
		// Mutates the cached entry: the size is stable for the lifetime
		// of the local image and re-resolution is cheap when absent.
		app.EstimatedSizeMB = int(total / (1024 * 1024))
	}
	return app.EstimatedSizeMB
}

// readFreeBytes reports the free bytes on the filesystem that holds the data
// directory, falling back to the root filesystem when the data directory
// cannot be read.
func (m *appsModule) readFreeBytes() (uint64, error) {
	if m.freeBytes != nil {
		return m.freeBytes()
	}
	path := m.dataDir
	if path == "" {
		path = "/"
	}
	usage, err := disk.Usage(path)
	if err != nil {
		if usage, err = disk.Usage("/"); err != nil {
			return 0, err
		}
	}
	return usage.Free, nil
}
