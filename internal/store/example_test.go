package store_test

import (
	"fmt"

	"github.com/strings77wzq/golem/internal/client/llm"
	"github.com/strings77wzq/golem/internal/store"
)

func ExampleNewSession() {
	sess := store.NewSession("test-session")

	msg := llm.Message{
		Role:    llm.RoleUser,
		Content: "hello",
	}
	sess.AddMessage(msg)

	fmt.Println(sess.MessageCount())
	// Output: 1
}

func ExampleNewMemoryStore() {
	st := store.NewMemoryStore()

	sess := store.NewSession("session-123")
	_ = st.Save(sess)

	retrieved, ok := st.Get("session-123")
	if ok {
		fmt.Println(retrieved.ID)
	}
	// Output: session-123
}
