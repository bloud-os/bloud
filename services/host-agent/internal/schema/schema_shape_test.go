// SPDX-License-Identifier: AGPL-3.0-only

package schema

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// releasedBaselineVersion is the ledger version of the frozen schema in
// testdata/baseline.sql.
const releasedBaselineVersion = 15

// TestSchemaShapeMatchesLedgerFromReleasedBaseline starts an upgrade from the
// frozen last released schema and checks that the ledger reaches the shape of
// the current schema.sql.
func TestSchemaShapeMatchesLedgerFromReleasedBaseline(t *testing.T) {
	baseline, err := os.ReadFile(filepath.Join("testdata", "baseline.sql"))
	if err != nil {
		t.Fatalf("read baseline schema: %v", err)
	}

	upgraded := openRawDB(t)
	if _, err := upgraded.Exec(string(baseline)); err != nil {
		t.Fatalf("apply baseline schema: %v", err)
	}
	stampBaseline(t, upgraded)
	if err := Migrate(upgraded); err != nil {
		t.Fatalf("Migrate from baseline: %v", err)
	}

	current := openRawDB(t)
	if _, err := current.Exec(SQL); err != nil {
		t.Fatalf("apply schema.sql: %v", err)
	}

	currentShape := snapshotShape(t, current)
	upgradedShape := snapshotShape(t, upgraded)
	for _, diff := range shapeDiff(currentShape, upgradedShape) {
		t.Error(diff)
	}
}

// stampBaseline marks the released baseline as already applied so Migrate runs
// only the ledger entries added since that release.
func stampBaseline(t *testing.T, db *sql.DB) {
	t.Helper()
	if _, err := db.Exec(`CREATE TABLE schema_migrations (
		version INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		applied_at TEXT NOT NULL DEFAULT (datetime('now'))
	)`); err != nil {
		t.Fatalf("create baseline ledger: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO schema_migrations (version, name) VALUES (?, 'frozen baseline')`,
		releasedBaselineVersion); err != nil {
		t.Fatalf("stamp baseline ledger: %v", err)
	}
}

func snapshotShape(t *testing.T, db *sql.DB) map[string]string {
	t.Helper()
	shape := map[string]string{}
	tables := queryStrings(t, db, `SELECT name FROM sqlite_master
		WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name != 'schema_migrations'
		ORDER BY name`)
	for _, table := range tables {
		shape["table:"+table] = "present"
		addTableColumns(t, db, shape, table)
		addTableIndexes(t, db, shape, table)
	}
	return shape
}

func addTableColumns(t *testing.T, db *sql.DB, shape map[string]string, table string) {
	t.Helper()
	rows, err := db.Query(fmt.Sprintf(`PRAGMA table_info(%s)`, quoteIdentifier(table)))
	if err != nil {
		t.Fatalf("table_info %s: %v", table, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var cid, notnull, pk int
		var name, ctype string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			t.Fatalf("scan table_info %s: %v", table, err)
		}
		shape["column:"+table+"."+name] = fmt.Sprintf("type=%s notnull=%d default=%s pk=%d",
			ctype, notnull, defaultText(dflt), pk)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate table_info %s: %v", table, err)
	}
}

func addTableIndexes(t *testing.T, db *sql.DB, shape map[string]string, table string) {
	t.Helper()
	rows, err := db.Query(fmt.Sprintf(`PRAGMA index_list(%s)`, quoteIdentifier(table)))
	if err != nil {
		t.Fatalf("index_list %s: %v", table, err)
	}
	type indexRow struct {
		name            string
		unique, partial int
		origin          string
	}
	var indexes []indexRow
	for rows.Next() {
		var seq int
		var idx indexRow
		if err := rows.Scan(&seq, &idx.name, &idx.unique, &idx.origin, &idx.partial); err != nil {
			t.Fatalf("scan index_list %s: %v", table, err)
		}
		indexes = append(indexes, idx)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		t.Fatalf("iterate index_list %s: %v", table, err)
	}
	_ = rows.Close()
	for _, idx := range indexes {
		shape["index:"+table+"."+idx.name] = fmt.Sprintf("unique=%d origin=%s partial=%d columns=%s",
			idx.unique, idx.origin, idx.partial, indexColumns(t, db, idx.name))
	}
}

func indexColumns(t *testing.T, db *sql.DB, index string) string {
	t.Helper()
	rows, err := db.Query(fmt.Sprintf(`PRAGMA index_info(%s)`, quoteIdentifier(index)))
	if err != nil {
		t.Fatalf("index_info %s: %v", index, err)
	}
	defer func() { _ = rows.Close() }()
	var columns []string
	for rows.Next() {
		var seq, cid int
		var name sql.NullString
		if err := rows.Scan(&seq, &cid, &name); err != nil {
			t.Fatalf("scan index_info %s: %v", index, err)
		}
		columns = append(columns, name.String)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate index_info %s: %v", index, err)
	}
	return strings.Join(columns, ",")
}

func queryStrings(t *testing.T, db *sql.DB, query string) []string {
	t.Helper()
	rows, err := db.Query(query)
	if err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			t.Fatalf("scan query %q: %v", query, err)
		}
		out = append(out, value)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate query %q: %v", query, err)
	}
	return out
}

func shapeDiff(current, upgraded map[string]string) []string {
	keys := map[string]bool{}
	for key := range current {
		keys[key] = true
	}
	for key := range upgraded {
		keys[key] = true
	}
	ordered := make([]string, 0, len(keys))
	for key := range keys {
		ordered = append(ordered, key)
	}
	sort.Strings(ordered)

	var diffs []string
	for _, key := range ordered {
		cur, curOK := current[key]
		up, upOK := upgraded[key]
		if curOK && upOK && cur == up {
			continue
		}
		switch {
		case !upOK:
			diffs = append(diffs, fmt.Sprintf("%s exists in schema.sql but not after baseline + ledger (%s)", key, cur))
		case !curOK:
			diffs = append(diffs, fmt.Sprintf("%s exists after baseline + ledger but not in schema.sql (%s)", key, up))
		default:
			diffs = append(diffs, fmt.Sprintf("%s differs: schema.sql=%s baseline+ledger=%s", key, cur, up))
		}
	}
	return diffs
}

func quoteIdentifier(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func defaultText(value sql.NullString) string {
	if !value.Valid {
		return "<none>"
	}
	return value.String
}
