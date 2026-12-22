package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/strings77wzq/golem/internal/client/llm"
)

func TestSQLiteStore_MigrationsAndSaveGet(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	st, err := NewSQLiteStore(dbPath)
	if err != nil {
		t.Fatalf("NewSQLiteStore failed: %v", err)
	}
	defer st.Close()

	var count int
	if err := st.db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='sessions'").Scan(&count); err != nil || count != 1 {
		t.Fatalf("expected sessions table, count=%d err=%v", count, err)
	}
	if err := st.db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='schema_migrations'").Scan(&count); err != nil || count != 1 {
		t.Fatalf("expected schema_migrations table, count=%d err=%v", count, err)
	}

	sess := NewSession("test-1")
	sess.AddMessage(llm.Message{Role: llm.RoleUser, Content: "hello"})
	sess.AddMessage(llm.Message{Role: llm.RoleAssistant, Content: "hi there"})
	if err := st.Save(sess); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, ok := st.Get("test-1")
	if !ok {
		t.Fatal("Get returned false for saved session")
	}
	msgs := got.GetMessages()
	if len(msgs) != 2 || msgs[0].Content != "hello" || msgs[1].Role != llm.RoleAssistant {
		t.Fatalf("unexpected messages: %+v", msgs)
	}
}

func TestSQLiteStore_ListOrderUpdateDelete(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	st, err := NewSQLiteStore(dbPath)
	if err != nil {
		t.Fatalf("NewSQLiteStore failed: %v", err)
	}
	defer st.Close()

	now := time.Now().UTC().Truncate(time.Second)
	for i, id := range []string{"s1", "s2", "s3"} {
		s := NewSession(id)
		s.CreatedAt = now.Add(time.Duration(i) * time.Minute)
		s.UpdatedAt = s.CreatedAt
		s.AddMessage(llm.Message{Role: llm.RoleUser, Content: "msg-" + id})
		s.UpdatedAt = s.CreatedAt
		if err := st.Save(s); err != nil {
			t.Fatalf("Save %s: %v", id, err)
		}
	}

	list := st.List()
	if len(list) != 3 || list[0].ID != "s3" || list[1].ID != "s2" || list[2].ID != "s1" {
		t.Fatalf("unexpected list order: %+v", list)
	}

	if err := st.Delete("s2"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, ok := st.Get("s2"); ok {
		t.Error("expected deleted session to be absent")
	}
}

func TestSQLiteStore_PersistenceAcrossReopen(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	st1, err := NewSQLiteStore(dbPath)
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	sess := NewSession("persist-1")
	sess.AddMessage(llm.Message{Role: llm.RoleUser, Content: "persisted"})
	if err := st1.Save(sess); err != nil {
		t.Fatalf("Save: %v", err)
	}
	st1.Close()

	st2, err := NewSQLiteStore(dbPath)
	if err != nil {
		t.Fatalf("NewSQLiteStore reopen: %v", err)
	}
	defer st2.Close()

	got, ok := st2.Get("persist-1")
	if !ok {
		t.Fatal("session not found after reopen")
	}
	msgs := got.GetMessages()
	if len(msgs) != 1 || msgs[0].Content != "persisted" {
		t.Errorf("unexpected messages after reopen: %+v", msgs)
	}
}

func TestSQLiteStore_BadPath(t *testing.T) {
	if _, err := NewSQLiteStore(filepath.Join(os.DevNull, "impossible", "path.db")); err == nil {
		t.Error("expected error for bad path, got nil")
	}
}
