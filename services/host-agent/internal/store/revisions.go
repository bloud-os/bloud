// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// EdgeKey identifies one integration edge. The provider is the provider
// instance identity: a catalog ID, a remote app catalog ID, a setting record
// ID, or the reserved setting value.
type EdgeKey struct {
	Consumer string
	Contract string
	Provider string
}

// IntegrationRevision is the durable desired and observed state of one
// integration edge. Secret values enter Desired as a one-way hash and never
// appear in a row.
type IntegrationRevision struct {
	Consumer       string
	Contract       string
	Provider       string
	Desired        string
	Applied        string
	Reason         string
	AppliedAt      string
	VerifiedAt     string
	VerifyMismatch bool
	LastError      string
	UpdatedAt      string
}

// NodeConfigRevision is the durable desired and applied state of the inputs
// that belong to a whole node rather than one edge.
type NodeConfigRevision struct {
	Node      string
	Desired   string
	Applied   string
	Reason    string
	AppliedAt string
	UpdatedAt string
}

// RevisionStore persists integration edge revisions and node config
// revisions. Writes come only from the orchestrator (invariant 1).
type RevisionStore struct {
	db *sql.DB
}

// NewRevisionStore creates a RevisionStore on an open DB.
func NewRevisionStore(db *sql.DB) *RevisionStore {
	return &RevisionStore{db: db}
}

const integrationRevisionColumns = "consumer, contract, provider, desired, applied, reason, applied_at, verified_at, verify_mismatch, last_error, updated_at"

const nodeConfigRevisionColumns = "node, desired, applied, reason, applied_at, updated_at"

// Upsert stores one integration revision, replacing an existing row for the
// same (consumer, contract, provider) edge.
func (s *RevisionStore) Upsert(rev *IntegrationRevision) error {
	if rev == nil {
		return fmt.Errorf("upsert integration revision: nil revision")
	}
	_, err := s.db.Exec(`
		INSERT INTO integration_revisions (`+integrationRevisionColumns+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, datetime('now'))
		ON CONFLICT(consumer, contract, provider) DO UPDATE SET
			desired = excluded.desired,
			applied = excluded.applied,
			reason = excluded.reason,
			applied_at = excluded.applied_at,
			verified_at = excluded.verified_at,
			verify_mismatch = excluded.verify_mismatch,
			last_error = excluded.last_error,
			updated_at = datetime('now')`,
		rev.Consumer, rev.Contract, rev.Provider, rev.Desired, rev.Applied, rev.Reason,
		rev.AppliedAt, rev.VerifiedAt, boolToInt(rev.VerifyMismatch), rev.LastError,
	)
	if err != nil {
		return fmt.Errorf("upsert integration revision %s/%s/%s: %w",
			rev.Consumer, rev.Contract, rev.Provider, err)
	}
	return nil
}

// GetByConsumer returns every revision row for one consumer, ordered by
// contract and provider.
func (s *RevisionStore) GetByConsumer(consumer string) ([]*IntegrationRevision, error) {
	rows, err := s.db.Query(`
		SELECT `+integrationRevisionColumns+`
		FROM integration_revisions
		WHERE consumer = ?
		ORDER BY contract, provider`, consumer)
	if err != nil {
		return nil, fmt.Errorf("get integration revisions for %s: %w", consumer, err)
	}
	defer func() { _ = rows.Close() }()

	revisions := []*IntegrationRevision{}
	for rows.Next() {
		rev, err := scanIntegrationRevision(rows)
		if err != nil {
			return nil, fmt.Errorf("get integration revisions for %s: %w", consumer, err)
		}
		revisions = append(revisions, rev)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("get integration revisions for %s: %w", consumer, err)
	}
	return revisions, nil
}

// ReconcileDelete removes every integration revision row whose edge is not in
// keep. keep is the current resolved edge set, so a row goes when its consumer
// is gone or its provider left the resolved set.
func (s *RevisionStore) ReconcileDelete(keep []EdgeKey) error {
	keepSet := make(map[EdgeKey]bool, len(keep))
	for _, key := range keep {
		keepSet[key] = true
	}

	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("reconcile integration revisions: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	rows, err := tx.Query(`SELECT consumer, contract, provider FROM integration_revisions`)
	if err != nil {
		return fmt.Errorf("reconcile integration revisions: read keys: %w", err)
	}
	var stale []EdgeKey
	for rows.Next() {
		var key EdgeKey
		if err := rows.Scan(&key.Consumer, &key.Contract, &key.Provider); err != nil {
			_ = rows.Close()
			return fmt.Errorf("reconcile integration revisions: scan key: %w", err)
		}
		if !keepSet[key] {
			stale = append(stale, key)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("reconcile integration revisions: iterate keys: %w", err)
	}
	_ = rows.Close()

	for _, key := range stale {
		if _, err := tx.Exec(`
			DELETE FROM integration_revisions
			WHERE consumer = ? AND contract = ? AND provider = ?`,
			key.Consumer, key.Contract, key.Provider); err != nil {
			return fmt.Errorf("reconcile integration revisions: delete %s/%s/%s: %w",
				key.Consumer, key.Contract, key.Provider, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("reconcile integration revisions: commit: %w", err)
	}
	return nil
}

// UpsertNode stores one node config revision, replacing an existing row for
// the same node.
func (s *RevisionStore) UpsertNode(rev *NodeConfigRevision) error {
	if rev == nil {
		return fmt.Errorf("upsert node config revision: nil revision")
	}
	_, err := s.db.Exec(`
		INSERT INTO node_config_revisions (`+nodeConfigRevisionColumns+`)
		VALUES (?, ?, ?, ?, ?, datetime('now'))
		ON CONFLICT(node) DO UPDATE SET
			desired = excluded.desired,
			applied = excluded.applied,
			reason = excluded.reason,
			applied_at = excluded.applied_at,
			updated_at = datetime('now')`,
		rev.Node, rev.Desired, rev.Applied, rev.Reason, rev.AppliedAt,
	)
	if err != nil {
		return fmt.Errorf("upsert node config revision %s: %w", rev.Node, err)
	}
	return nil
}

// GetNode returns one node config revision, or nil when the node has none.
func (s *RevisionStore) GetNode(node string) (*NodeConfigRevision, error) {
	row := s.db.QueryRow(`
		SELECT `+nodeConfigRevisionColumns+`
		FROM node_config_revisions
		WHERE node = ?`, node)
	var rev NodeConfigRevision
	err := row.Scan(&rev.Node, &rev.Desired, &rev.Applied, &rev.Reason, &rev.AppliedAt, &rev.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get node config revision %s: %w", node, err)
	}
	return &rev, nil
}

type revisionScanner interface {
	Scan(dest ...any) error
}

func scanIntegrationRevision(row revisionScanner) (*IntegrationRevision, error) {
	var rev IntegrationRevision
	var mismatch int
	err := row.Scan(&rev.Consumer, &rev.Contract, &rev.Provider, &rev.Desired, &rev.Applied,
		&rev.Reason, &rev.AppliedAt, &rev.VerifiedAt, &mismatch, &rev.LastError, &rev.UpdatedAt)
	if err != nil {
		return nil, err
	}
	rev.VerifyMismatch = mismatch != 0
	return &rev, nil
}
