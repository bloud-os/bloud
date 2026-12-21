// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"database/sql"
	"fmt"
)

// ChatSession is one conversation of the built-in assistant.
type ChatSession struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

// ChatMessage is one turn in a session. Role is "user" or "assistant".
type ChatMessage struct {
	ID        int64  `json:"id"`
	SessionID string `json:"session_id"`
	Role      string `json:"role"`
	Content   string `json:"content"`
	CreatedAt string `json:"created_at"`
}

// ChatStoreInterface is the read/write surface the chat API needs. It lives
// behind an interface so the router can be handed a fake in tests.
type ChatStoreInterface interface {
	CreateSession(id, title string) (*ChatSession, error)
	ListSessions() ([]*ChatSession, error)
	GetSession(id string) (*ChatSession, error)
	DeleteSession(id string) error
	SetTitle(id, title string) error
	Touch(id string) error
	AddMessage(sessionID, role, content string) (*ChatMessage, error)
	GetMessages(sessionID string) ([]*ChatMessage, error)
	DeleteMessage(id int64) error
}

// ChatStore persists chat sessions and messages in SQLite.
type ChatStore struct {
	db *sql.DB
}

// NewChatStore wires a ChatStore over the database.
func NewChatStore(db *sql.DB) *ChatStore {
	return &ChatStore{db: db}
}

var _ ChatStoreInterface = (*ChatStore)(nil)

const sessionColumns = "id, title, created_at, updated_at"

func (s *ChatStore) CreateSession(id, title string) (*ChatSession, error) {
	if _, err := s.db.Exec(
		`INSERT INTO chat_sessions (id, title) VALUES (?, ?)`, id, title,
	); err != nil {
		return nil, fmt.Errorf("create chat session: %w", err)
	}
	return s.GetSession(id)
}

func (s *ChatStore) ListSessions() ([]*ChatSession, error) {
	rows, err := s.db.Query(
		`SELECT ` + sessionColumns + ` FROM chat_sessions ORDER BY updated_at DESC`,
	)
	if err != nil {
		return nil, fmt.Errorf("list chat sessions: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []*ChatSession
	for rows.Next() {
		var sess ChatSession
		if err := rows.Scan(&sess.ID, &sess.Title, &sess.CreatedAt, &sess.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan chat session: %w", err)
		}
		out = append(out, &sess)
	}
	return out, rows.Err()
}

func (s *ChatStore) GetSession(id string) (*ChatSession, error) {
	var sess ChatSession
	err := s.db.QueryRow(
		`SELECT `+sessionColumns+` FROM chat_sessions WHERE id = ?`, id,
	).Scan(&sess.ID, &sess.Title, &sess.CreatedAt, &sess.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get chat session: %w", err)
	}
	return &sess, nil
}

func (s *ChatStore) DeleteSession(id string) error {
	if _, err := s.db.Exec(`DELETE FROM chat_sessions WHERE id = ?`, id); err != nil {
		return fmt.Errorf("delete chat session: %w", err)
	}
	return nil
}

func (s *ChatStore) SetTitle(id, title string) error {
	if _, err := s.db.Exec(
		`UPDATE chat_sessions SET title = ?, updated_at = datetime('now') WHERE id = ?`, title, id,
	); err != nil {
		return fmt.Errorf("set chat title: %w", err)
	}
	return nil
}

func (s *ChatStore) Touch(id string) error {
	if _, err := s.db.Exec(
		`UPDATE chat_sessions SET updated_at = datetime('now') WHERE id = ?`, id,
	); err != nil {
		return fmt.Errorf("touch chat session: %w", err)
	}
	return nil
}

func (s *ChatStore) AddMessage(sessionID, role, content string) (*ChatMessage, error) {
	res, err := s.db.Exec(
		`INSERT INTO chat_messages (session_id, role, content) VALUES (?, ?, ?)`,
		sessionID, role, content,
	)
	if err != nil {
		return nil, fmt.Errorf("add chat message: %w", err)
	}
	id, _ := res.LastInsertId()
	return &ChatMessage{ID: id, SessionID: sessionID, Role: role, Content: content}, nil
}

// DeleteMessage removes one message by id. Regenerate uses it to drop the
// trailing assistant answer before it re-runs the turn that produced it.
func (s *ChatStore) DeleteMessage(id int64) error {
	if _, err := s.db.Exec(`DELETE FROM chat_messages WHERE id = ?`, id); err != nil {
		return fmt.Errorf("delete chat message: %w", err)
	}
	return nil
}

func (s *ChatStore) GetMessages(sessionID string) ([]*ChatMessage, error) {
	rows, err := s.db.Query(
		`SELECT id, session_id, role, content, created_at FROM chat_messages WHERE session_id = ? ORDER BY id`,
		sessionID,
	)
	if err != nil {
		return nil, fmt.Errorf("get chat messages: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []*ChatMessage
	for rows.Next() {
		var m ChatMessage
		if err := rows.Scan(&m.ID, &m.SessionID, &m.Role, &m.Content, &m.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan chat message: %w", err)
		}
		out = append(out, &m)
	}
	return out, rows.Err()
}
