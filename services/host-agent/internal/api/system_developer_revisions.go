// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"time"

	"github.com/bloud-os/bloud/services/host-agent/internal/store"
)

// EdgeRevisionStoreInterface is the narrow read surface the developer graph
// needs from the revision store.
type EdgeRevisionStoreInterface interface {
	GetByConsumer(consumer string) ([]*store.IntegrationRevision, error)
}

// integrationRevisions reads one app's revision rows and indexes them by edge
// key. A read failure reads as no rows, so the graph reports unknown.
func (m *systemModule) integrationRevisions(consumer string) map[store.EdgeKey]*store.IntegrationRevision {
	out := map[store.EdgeKey]*store.IntegrationRevision{}
	if m.revisions == nil {
		return out
	}
	rows, err := m.revisions.GetByConsumer(consumer)
	if err != nil {
		if m.logger != nil {
			m.logger.Warn("failed to read integration revisions for developer graph", "consumer", consumer, "error", err)
		}
		return out
	}
	for _, row := range rows {
		if row == nil {
			continue
		}
		out[store.EdgeKey{Consumer: row.Consumer, Contract: row.Contract, Provider: row.Provider}] = row
	}
	return out
}

func parseRevisionTime(value string) time.Time {
	if value == "" {
		return time.Time{}
	}
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}
	}
	return parsed
}
