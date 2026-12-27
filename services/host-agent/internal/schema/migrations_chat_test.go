// SPDX-License-Identifier: AGPL-3.0-only

package schema

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

// The chat store moved to Hermes, so a migrated database must lose the old
// chat tables and the rows inside them. Old chats are not migrated.
func TestMigrate_DropsChatTablesAndRows(t *testing.T) {
	db := openRawDB(t)

	if _, err := db.Exec(`CREATE TABLE chat_sessions (
		id         TEXT PRIMARY KEY,
		title      TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL DEFAULT (datetime('now')),
		updated_at TEXT NOT NULL DEFAULT (datetime('now'))
	)`); err != nil {
		t.Fatalf("create chat_sessions: %v", err)
	}
	if _, err := db.Exec(`CREATE TABLE chat_messages (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		session_id TEXT NOT NULL REFERENCES chat_sessions(id) ON DELETE CASCADE,
		role       TEXT NOT NULL,
		content    TEXT NOT NULL,
		created_at TEXT NOT NULL DEFAULT (datetime('now'))
	)`); err != nil {
		t.Fatalf("create chat_messages: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO chat_sessions (id, title) VALUES ('old', 'old chat')`); err != nil {
		t.Fatalf("seed chat session: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO chat_messages (session_id, role, content) VALUES ('old', 'user', 'hello')`); err != nil {
		t.Fatalf("seed chat message: %v", err)
	}

	if err := Migrate(db); err != nil {
		t.Fatalf("Migrate: %v", err)
	}

	for _, table := range []string{"chat_messages", "chat_sessions"} {
		ok, err := tableExists(db, table)
		if err != nil {
			t.Fatalf("tableExists %s: %v", table, err)
		}
		if ok {
			t.Errorf("%s survived the chat cleanup migration", table)
		}
	}
}

// The migration logs each dropped table and its row count, so the operator sees
// that old conversations did not survive the upgrade.
func TestMigrate_LogsDroppedChatRows(t *testing.T) {
	db := openRawDB(t)
	if _, err := db.Exec(`CREATE TABLE chat_sessions (
		id         TEXT PRIMARY KEY,
		title      TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL DEFAULT (datetime('now')),
		updated_at TEXT NOT NULL DEFAULT (datetime('now'))
	)`); err != nil {
		t.Fatalf("create chat_sessions: %v", err)
	}
	if _, err := db.Exec(`CREATE TABLE chat_messages (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		session_id TEXT NOT NULL REFERENCES chat_sessions(id) ON DELETE CASCADE,
		role       TEXT NOT NULL,
		content    TEXT NOT NULL,
		created_at TEXT NOT NULL DEFAULT (datetime('now'))
	)`); err != nil {
		t.Fatalf("create chat_messages: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO chat_sessions (id, title) VALUES ('old', 'old chat')`); err != nil {
		t.Fatalf("seed chat session: %v", err)
	}
	for _, content := range []string{"hello", "bye"} {
		if _, err := db.Exec(`INSERT INTO chat_messages (session_id, role, content) VALUES ('old', 'user', ?)`, content); err != nil {
			t.Fatalf("seed chat message: %v", err)
		}
	}

	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	if err := Migrate(db); err != nil {
		t.Fatalf("Migrate: %v", err)
	}

	output := logs.String()
	for _, want := range []string{
		"table=chat_messages rows=2",
		"table=chat_sessions rows=1",
		"not migrated",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("log output missing %q:\n%s", want, output)
		}
	}
}

// Entry 14 creates empty chat tables on a fresh database, and entry 20 drops
// them. No chat row is lost, so the migration must log no drop warning.
func TestMigrate_FreshInstallLogsNoChatDrop(t *testing.T) {
	db := openRawDB(t)

	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	if err := Migrate(db); err != nil {
		t.Fatalf("Migrate: %v", err)
	}

	for _, table := range []string{"chat_messages", "chat_sessions"} {
		ok, err := tableExists(db, table)
		if err != nil {
			t.Fatalf("tableExists %s: %v", table, err)
		}
		if ok {
			t.Errorf("%s survived migration 20 on a fresh database", table)
		}
	}

	if output := logs.String(); strings.Contains(output, "dropping old chat table") {
		t.Errorf("fresh install logged a chat drop warning:\n%s", output)
	}
}
