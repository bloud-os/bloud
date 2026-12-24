// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"database/sql"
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

// PositionStore manages per-user grid positions in user_app_positions.
type PositionStore struct {
	db *sql.DB
}

func NewPositionStore(db *sql.DB) *PositionStore {
	return &PositionStore{db: db}
}

// GetForUser returns all stored positions for a user.
func (s *PositionStore) GetForUser(username string) ([]Position, error) {
	rows, err := s.db.Query(`
		SELECT element_id, element_type, x, y, w, h
		FROM user_app_positions
		WHERE username = ?
	`, username)
	if err != nil {
		return nil, fmt.Errorf("query positions: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var positions []Position
	for rows.Next() {
		var p Position
		var x, y sql.NullInt64
		if err := rows.Scan(&p.ElementID, &p.ElementType, &x, &y, &p.W, &p.H); err != nil {
			return nil, fmt.Errorf("scan position: %w", err)
		}
		p.X = nullableInt(x)
		p.Y = nullableInt(y)
		positions = append(positions, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("query positions: %w", err)
	}
	return positions, nil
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

// SetForUser replaces all positions for a user in a single transaction.
func (s *PositionStore) SetForUser(username string, positions []Position) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec("DELETE FROM user_app_positions WHERE username = ?", username); err != nil {
		return fmt.Errorf("delete positions: %w", err)
	}

	for _, p := range positions {
		if _, err := tx.Exec(`
			INSERT INTO user_app_positions (username, element_id, element_type, x, y, w, h)
			VALUES (?, ?, ?, ?, ?, ?, ?)
		`, username, p.ElementID, p.ElementType, p.X, p.Y, p.W, p.H); err != nil {
			return fmt.Errorf("insert position %s: %w", p.ElementID, err)
		}
	}

	return tx.Commit()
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
