// SPDX-License-Identifier: AGPL-3.0-only

package store

// ChangeKind names what a store write did, so the change callback carries the
// intent instead of a bare "something changed".
type ChangeKind string

const (
	// ChangeInstall is a new app row, or a re-install of an existing one.
	ChangeInstall ChangeKind = "install"
	// ChangeStatus is a lifecycle status transition.
	ChangeStatus ChangeKind = "status"
	// ChangeError is a last-error text change. The status itself did not move.
	ChangeError ChangeKind = "error"
	// ChangeRename is a display-name change.
	ChangeRename ChangeKind = "rename"
	// ChangeSystem is a system-app registration or refresh.
	ChangeSystem ChangeKind = "system"
	// ChangeUpsert is an external app record written.
	ChangeUpsert ChangeKind = "upsert"
	// ChangeRemove is an app or external app record deleted.
	ChangeRemove ChangeKind = "remove"
)

// Change is the intent one store write reports to its change callback. ID is
// the catalog id (app stores) or the record id (external app store). Status
// is set only for ChangeStatus.
type Change struct {
	Kind   ChangeKind
	ID     string
	Status AppStatus
}
