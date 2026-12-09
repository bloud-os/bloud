// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"github.com/bloud-os/bloud/services/host-agent/internal/eventbus"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
)

// publishAppChange maps one app-store write onto the event bus. A status
// transition is a delta: the full snapshot never rides a status tick. An
// uninstall is a delta too. An install announces the new tile with its
// record, falling back to a snapshot when the record cannot be read back.
// Every other write (rename, error text, system app) reshapes the home
// payload in a way a delta cannot carry, so it resnapshots.
func (d *routerDeps) publishAppChange(ch store.Change) {
	switch ch.Kind {
	case store.ChangeStatus:
		d.eventsBus.Publish(eventbus.Event{
			Type:      eventbus.TypeAppStatus,
			AppStatus: &eventbus.AppStatusInfo{CatalogID: ch.ID, Status: string(ch.Status)},
		})
	case store.ChangeRemove:
		d.eventsBus.Publish(eventbus.Event{
			Type:    eventbus.TypeElementRemoved,
			Element: &eventbus.ElementInfo{Type: "app", ID: ch.ID},
		})
	case store.ChangeInstall:
		d.publishInstall(ch.ID)
	default:
		d.eventsBus.Publish(eventbus.Event{Type: eventbus.TypeAppsChanged})
	}
}

// publishInstall announces a newly recorded app with the row it just wrote,
// shaped like the home payload carries it, so the dashboard can render the
// tile's record before any snapshot confirms it. The catalog adds the two
// catalog-derived flags. A read that fails falls back to the snapshot: the
// row exists either way, and the snapshot is the honest carrier.
func (d *routerDeps) publishInstall(catalogID string) {
	app, err := d.appStore.GetByCatalogID(catalogID)
	if err != nil || app == nil {
		d.eventsBus.Publish(eventbus.Event{Type: eventbus.TypeAppsChanged})
		return
	}
	item := appWithPosition{InstalledApp: app}
	if cat, err := d.catalogCache.Get(catalogID); err == nil && cat != nil {
		item.Headless = cat.Headless
		item.HasClientAccess = cat.HasClientAccess()
	}
	d.eventsBus.Publish(eventbus.Event{
		Type:    eventbus.TypeElementAdded,
		Element: &eventbus.ElementInfo{Type: "app", ID: catalogID, App: item},
	})
}
