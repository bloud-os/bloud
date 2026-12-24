// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// ElementTypeApp is the element_type value of an installed app's grid tile.
// It matches the dashboard grid element kind of the same name. Uninstall uses
// it to drop the app's saved position, so the type is named here rather than
// hardcoded at the call site.
const ElementTypeApp = "app"

// Position represents a single grid element's position for a user.
type Position struct {
	ElementID   string `json:"id"`
	ElementType string `json:"type"`
	X           *int   `json:"x"`
	Y           *int   `json:"y"`
	W           int    `json:"w"`
	H           int    `json:"h"`
}

// RevisionConflictError is returned when a layout write carries a revision
// that is not the stored one. CurrentRevision is the revision the user now
// has, so the caller can report a conflict without another read.
type RevisionConflictError struct {
	CurrentRevision int
}

func (e *RevisionConflictError) Error() string {
	return fmt.Sprintf("layout revision conflict: current revision is %d", e.CurrentRevision)
}

// PositionStore manages per-user grid positions in user_app_positions.
type PositionStore struct {
	db *sql.DB
}

func NewPositionStore(db *sql.DB) *PositionStore {
	return &PositionStore{db: db}
}

// GetForUser returns all stored positions for a user and the revision they
// were read at. A user with no preferences row starts at revision 0.
func (s *PositionStore) GetForUser(username string) ([]Position, int, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, 0, fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	revision, err := layoutRevision(tx, username)
	if err != nil {
		return nil, 0, err
	}

	rows, err := tx.Query(`
		SELECT element_id, element_type, x, y, w, h
		FROM user_app_positions
		WHERE username = ?
	`, username)
	if err != nil {
		return nil, 0, fmt.Errorf("query positions: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var positions []Position
	for rows.Next() {
		var p Position
		var x, y sql.NullInt64
		if err := rows.Scan(&p.ElementID, &p.ElementType, &x, &y, &p.W, &p.H); err != nil {
			return nil, 0, fmt.Errorf("scan position: %w", err)
		}
		p.X = nullableInt(x)
		p.Y = nullableInt(y)
		positions = append(positions, p)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("query positions: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, 0, fmt.Errorf("commit read: %w", err)
	}
	return positions, revision, nil
}

// nullableInt converts one SQLite nullable integer into the pointer shape a
// Position carries.
func nullableInt(n sql.NullInt64) *int {
	if !n.Valid {
		return nil
	}
	v := int(n.Int64)
	return &v
}

func layoutRevision(tx *sql.Tx, username string) (int, error) {
	var revision int
	err := tx.QueryRow(`SELECT layout_revision FROM user_preferences WHERE username = ?`, username).Scan(&revision)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read layout revision: %w", err)
	}
	return revision, nil
}

// SetForUser replaces all positions for a user in a single transaction when
// the stored revision equals revision. A successful write increments the
// revision and returns it; a stale write changes nothing and returns
// *RevisionConflictError with the current revision.
func (s *PositionStore) SetForUser(username string, positions []Position, revision int) (int, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	updated, err := bumpLayoutRevision(tx, username, revision)
	if err != nil {
		return 0, err
	}
	if !updated {
		current, err := layoutRevision(tx, username)
		if err != nil {
			return 0, err
		}
		return 0, &RevisionConflictError{CurrentRevision: current}
	}

	if _, err := tx.Exec("DELETE FROM user_app_positions WHERE username = ?", username); err != nil {
		return 0, fmt.Errorf("delete positions: %w", err)
	}

	for _, p := range positions {
		if _, err := tx.Exec(`
			INSERT INTO user_app_positions (username, element_id, element_type, x, y, w, h)
			VALUES (?, ?, ?, ?, ?, ?, ?)
		`, username, p.ElementID, p.ElementType, p.X, p.Y, p.W, p.H); err != nil {
			return 0, fmt.Errorf("insert position %s: %w", p.ElementID, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit layout: %w", err)
	}
	return revision + 1, nil
}

// bumpLayoutRevision advances the user's revision only when it matches the
// expected value. The conditional UPDATE takes the write lock first, so two
// writers from the same revision serialize and the second sees the conflict.
func bumpLayoutRevision(tx *sql.Tx, username string, revision int) (bool, error) {
	res, err := tx.Exec(`
		UPDATE user_preferences
		SET layout_revision = layout_revision + 1
		WHERE username = ? AND layout_revision = ?
	`, username, revision)
	if err != nil {
		return false, fmt.Errorf("update layout revision: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("layout revision rows: %w", err)
	}
	if affected > 0 {
		return true, nil
	}
	if revision != 0 {
		return false, nil
	}
	// A first save creates the preferences row at revision 0, then retries
	// the same conditional update so a concurrent first save still conflicts.
	inserted, err := tx.Exec(`INSERT OR IGNORE INTO user_preferences (username) VALUES (?)`, username)
	if err != nil {
		return false, fmt.Errorf("create user preferences: %w", err)
	}
	rows, err := inserted.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("create user preferences rows: %w", err)
	}
	if rows == 0 {
		return false, nil
	}
	res, err = tx.Exec(`
		UPDATE user_preferences
		SET layout_revision = layout_revision + 1
		WHERE username = ? AND layout_revision = ?
	`, username, revision)
	if err != nil {
		return false, fmt.Errorf("update layout revision: %w", err)
	}
	affected, err = res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("layout revision rows: %w", err)
	}
	return affected > 0, nil
}

// DeleteForElement removes every user's position row for one grid element.
// Uninstall calls it so an uninstalled app's saved position does not linger
// and resurface if the app is reinstalled under the same catalog id. Deleting
// across all users is correct because the app row itself is global: once it is
// gone, no user can place it again, so every row for it is orphaned.
func (s *PositionStore) DeleteForElement(elementID, elementType string) error {
	if _, err := s.db.Exec(`
		DELETE FROM user_app_positions WHERE element_id = ? AND element_type = ?
	`, elementID, elementType); err != nil {
		return fmt.Errorf("delete positions for %s: %w", elementID, err)
	}
	return nil
}
