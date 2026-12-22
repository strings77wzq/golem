package mcp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/strings77wzq/golem/core/flight"
)

func TestFlightTools(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "db")
	if err := os.WriteFile(db, nil, 0600); err != nil {
		t.Fatal(err)
	}
	engine, err := flight.Open(t.Context(), db, filepath.Join(dir, "events.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := engine.Close(); err != nil {
			t.Error(err)
		}
	})
	client := connectServerClient(t, NewFlightServer(engine, "test"))
	for _, tc := range []struct {
		name string
		args map[string]any
		code string
	}{
		{"db_schema", nil, ""},
		{"db_explain", map[string]any{"sql": "SELECT 1"}, ""},
		{"db_query", map[string]any{"sql": "SELECT 1"}, ""},
		{"db_query", map[string]any{"sql": "DELETE FROM x"}, "READ_ONLY_MODE_VIOLATION"},
		{"db_schema", map[string]any{"sql": "SELECT 1"}, "INVALID_ARGUMENTS"},
		{"db_query", map[string]any{"sql": false}, "INVALID_ARGUMENTS"},
		{"db_query", map[string]any{"sql": strings.Repeat("x", maxCallArgumentsBytes)}, "INVALID_ARGUMENTS"},
	} {
		r, err := client.CallTool(context.Background(), &sdk.CallToolParams{Name: tc.name, Arguments: tc.args})
		if err != nil {
			t.Fatal(err)
		}
		var reply flight.Response
		if len(r.Content) != 1 || json.Unmarshal([]byte(r.Content[0].(*sdk.TextContent).Text), &reply) != nil || tc.code != reply.Code || r.IsError != (tc.code != "") {
			t.Fatalf("tool=%s want %q, got %+v", tc.name, tc.code, reply)
		}
	}
}
