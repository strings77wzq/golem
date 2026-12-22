package store

import (
	"sync"
	"testing"

	"github.com/strings77wzq/golem/internal/client/llm"
)

func TestMemoryStoreSaveAndGet(t *testing.T) {
	st := NewMemoryStore()
	sess := NewSession("test-id")
	sess.AddMessage(llm.Message{Role: llm.RoleUser, Content: "Hello"})

	if err := st.Save(sess); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	retrieved, ok := st.Get("test-id")
	if !ok {
		t.Fatal("expected session to be found")
	}

	if retrieved.ID != "test-id" {
		t.Errorf("expected ID 'test-id', got %q", retrieved.ID)
	}

	if retrieved.MessageCount() != 1 {
		t.Errorf("expected 1 message, got %d", retrieved.MessageCount())
	}
}

func TestMemoryStoreGetNotFound(t *testing.T) {
	st := NewMemoryStore()

	sess, ok := st.Get("non-existent")
	if ok {
		t.Error("expected session to not be found")
	}

	if sess != nil {
		t.Error("expected nil session for non-existent ID")
	}
}

func TestMemoryStoreDelete(t *testing.T) {
	st := NewMemoryStore()
	sess := NewSession("test-id")

	if err := st.Save(sess); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	if _, ok := st.Get("test-id"); !ok {
		t.Fatal("expected session to be found before delete")
	}

	if err := st.Delete("test-id"); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}

	if _, ok := st.Get("test-id"); ok {
		t.Error("expected session to be deleted")
	}
}

func TestMemoryStoreList(t *testing.T) {
	st := NewMemoryStore()

	for _, id := range []string{"id1", "id2", "id3"} {
		if err := st.Save(NewSession(id)); err != nil {
			t.Fatalf("Save failed: %v", err)
		}
	}

	sessions := st.List()
	if len(sessions) != 3 {
		t.Errorf("expected 3 sessions, got %d", len(sessions))
	}

	ids := make(map[string]bool)
	for _, s := range sessions {
		ids[s.ID] = true
	}
	if !ids["id1"] || !ids["id2"] || !ids["id3"] {
		t.Error("expected all three session IDs in list")
	}
}

func TestMemoryStoreConcurrentAccess(t *testing.T) {
	st := NewMemoryStore()
	var wg sync.WaitGroup
	numGoroutines := 50

	for i := 0; i < numGoroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sess := NewSession("concurrent-test")
			sess.AddMessage(llm.Message{
				Role:    llm.RoleUser,
				Content: "message",
			})
			if err := st.Save(sess); err != nil {
				t.Errorf("Save failed: %v", err)
			}
			_, _ = st.Get("concurrent-test")
		}()
	}

	wg.Wait()

	sess, ok := st.Get("concurrent-test")
	if !ok {
		t.Fatal("expected session to be found after concurrent access")
	}

	if sess.ID != "concurrent-test" {
		t.Errorf("expected ID 'concurrent-test', got %q", sess.ID)
	}
}
