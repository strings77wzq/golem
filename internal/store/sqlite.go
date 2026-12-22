package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	_ "modernc.org/sqlite"

	"github.com/strings77wzq/golem/internal/client/llm"
)

// SQLiteStore persists conversation sessions in a local SQLite database.
type SQLiteStore struct {
	db *sql.DB
}

// NewSQLiteStore opens (or initializes) a SQLite session database at dbPath.
func NewSQLiteStore(dbPath string) (*SQLiteStore, error) {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}

	if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		db.Close() //nolint:errcheck
		return nil, fmt.Errorf("failed to set journal_mode: %w", err)
	}

	if _, err := db.Exec("PRAGMA foreign_keys=ON"); err != nil {
		db.Close() //nolint:errcheck
		return nil, fmt.Errorf("failed to enable foreign_keys: %w", err)
	}

	if _, err := db.Exec("PRAGMA busy_timeout=5000"); err != nil {
		db.Close() //nolint:errcheck
		return nil, fmt.Errorf("failed to set busy_timeout: %w", err)
	}

	if err := runMigrations(db); err != nil {
		db.Close() //nolint:errcheck
		return nil, fmt.Errorf("failed to run migrations: %w", err)
	}

	return &SQLiteStore{db: db}, nil
}

// Close releases the underlying SQLite connection.
func (s *SQLiteStore) Close() error {
	return s.db.Close()
}

// Get retrieves a session by ID.
func (s *SQLiteStore) Get(id string) (*Session, bool) {
	var messagesJSON []byte
	var createdAtStr, updatedAtStr string

	err := s.db.QueryRow(
		"SELECT messages, created_at, updated_at FROM sessions WHERE id = ?",
		id,
	).Scan(&messagesJSON, &createdAtStr, &updatedAtStr)
	if err != nil {
		return nil, false
	}

	sess, err := decodeSession(id, messagesJSON, createdAtStr, updatedAtStr)
	if err != nil {
		return nil, false
	}
	return sess, true
}

// Save creates or updates a session record.
func (s *SQLiteStore) Save(sess *Session) error {
	data, err := json.Marshal(sess.GetMessages())
	if err != nil {
		return fmt.Errorf("marshaling messages: %w", err)
	}

	_, err = s.db.Exec(
		"INSERT OR REPLACE INTO sessions (id, messages, created_at, updated_at) VALUES (?, ?, ?, ?)",
		sess.ID,
		data,
		sess.CreatedAt.UTC().Format(time.RFC3339),
		sess.UpdatedAt.UTC().Format(time.RFC3339),
	)
	if err != nil {
		return fmt.Errorf("failed to save session: %w", err)
	}
	return nil
}

// Delete removes a session by ID.
func (s *SQLiteStore) Delete(id string) error {
	if _, err := s.db.Exec("DELETE FROM sessions WHERE id = ?", id); err != nil {
		return fmt.Errorf("failed to delete session: %w", err)
	}
	return nil
}

// List retrieves all sessions ordered by most recently updated first.
func (s *SQLiteStore) List() []*Session {
	rows, err := s.db.Query("SELECT id, messages, created_at, updated_at FROM sessions ORDER BY updated_at DESC")
	if err != nil {
		return nil
	}
	defer rows.Close() //nolint:errcheck

	var sessions []*Session
	for rows.Next() {
		var id string
		var messagesJSON []byte
		var createdAtStr, updatedAtStr string

		if err := rows.Scan(&id, &messagesJSON, &createdAtStr, &updatedAtStr); err != nil {
			continue
		}
		sess, err := decodeSession(id, messagesJSON, createdAtStr, updatedAtStr)
		if err != nil {
			continue
		}
		sessions = append(sessions, sess)
	}
	return sessions
}

func decodeSession(id string, messagesJSON []byte, createdAtStr, updatedAtStr string) (*Session, error) {
	var msgs []llm.Message
	if len(messagesJSON) > 0 {
		if err := json.Unmarshal(messagesJSON, &msgs); err != nil {
			return nil, fmt.Errorf("unmarshaling messages: %w", err)
		}
	}
	if msgs == nil {
		msgs = []llm.Message{}
	}
	createdAt, err := time.Parse(time.RFC3339, createdAtStr)
	if err != nil {
		return nil, fmt.Errorf("parsing created_at: %w", err)
	}
	updatedAt, err := time.Parse(time.RFC3339, updatedAtStr)
	if err != nil {
		return nil, fmt.Errorf("parsing updated_at: %w", err)
	}
	return &Session{
		ID:        id,
		Messages:  msgs,
		CreatedAt: createdAt,
		UpdatedAt: updatedAt,
	}, nil
}
