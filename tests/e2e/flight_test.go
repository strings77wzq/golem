package e2e

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/strings77wzq/golem/tests/e2e/helpers"
)

type flightReply struct {
	Truncated bool
	Reason    string   `json:"truncation_reason"`
	Trace     string   `json:"trace_id"`
	Status    string   `json:"status"`
	Code      string   `json:"code"`
	Columns   []string `json:"columns"`
	Rows      [][]any  `json:"rows"`
	Redacted  int      `json:"redacted_cells"`
	Trust     string   `json:"data_trust"`
}

func TestReadOnlyFlight(t *testing.T) {
	bin, db := helpers.BuildGolem(t), helpers.SeedDemoDB(t)
	dir := t.TempDir()
	ledger := filepath.Join(dir, "flight.db")
	run := func(want int, args ...string) []byte {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin, args...)
		cmd.Dir = dir
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != want || !json.Valid(out) || stderr.Len() != 0 {
			t.Fatalf("%v: want exit %d with JSON, got %v stdout=%q stderr=%q", args, want, err, out, stderr.String())
		}
		return out
	}
	decode := func(data []byte) flightReply {
		t.Helper()
		var r flightReply
		if err := json.Unmarshal(data, &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	const write = "UPDATE users SET name='private-needle' WHERE id=1"
	if r := decode(run(2, "check", "--sql", write)); r.Code != "READ_ONLY_MODE_VIOLATION" {
		t.Fatal(r)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "mcp", "--db", db, "--flight-db", ledger)
	cmd.Dir = dir
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = in.Close()
		if err := cmd.Wait(); err != nil {
			t.Errorf("mcp: %v %s", err, stderr.String())
		}
	}()
	scanner := bufio.NewScanner(out)
	scanner.Buffer(nil, 1<<20)
	mcpHandshake(t, in, scanner)
	id := 0
	rpc := func(method string, params any) json.RawMessage {
		t.Helper()
		id++
		if err := json.NewEncoder(in).Encode(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
			t.Fatal(err)
		}
		if !scanner.Scan() {
			t.Fatalf("no response for %s: %v", method, scanner.Err())
		}
		var msg struct {
			ID     int
			Result json.RawMessage
			Error  json.RawMessage
		}
		if err := json.Unmarshal(scanner.Bytes(), &msg); err != nil || msg.ID != id || msg.Error != nil {
			t.Fatalf("bad response: %s", scanner.Text())
		}
		return msg.Result
	}
	var list struct{ Tools []struct{ Name string } }
	if err := json.Unmarshal(rpc("tools/list", map[string]any{}), &list); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range list.Tools {
		names = append(names, tool.Name)
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"db_explain", "db_query", "db_schema"}) {
		t.Fatalf("unexpected surface %v", names)
	}
	call := func(tool string, args map[string]string, fail bool) flightReply {
		t.Helper()
		raw := rpc("tools/call", map[string]any{"name": tool, "arguments": args})
		var result struct {
			IsError bool
			Content []struct{ Text string }
		}
		if err := json.Unmarshal(raw, &result); err != nil || result.IsError != fail || len(result.Content) != 1 || len(raw) > 65536 {
			t.Fatalf("unexpected result: %s", raw)
		}
		return decode([]byte(result.Content[0].Text))
	}
	wide := "SELECT '" + strings.Repeat("界", 600) + "' AS txt FROM users a, users b, users c"
	if r := call("db_query", map[string]string{"sql": wide}, false); !r.Truncated || r.Reason != "bytes" || len(r.Rows) == 0 {
		t.Fatal("expected whole row truncation before the MCP byte cap")
	}
	rejected := call("db_query", map[string]string{"sql": write}, true)
	if rejected.Trace == "" || rejected.Status != "DENIED" || rejected.Code != "READ_ONLY_MODE_VIOLATION" {
		t.Fatal(rejected)
	}
	queried := call("db_query", map[string]string{"sql": "SELECT id AS k,age AS k,email FROM users ORDER BY id"}, false)
	if queried.Status != "OK" || queried.Trace == "" || queried.Trust == "" || queried.Redacted != 5 || len(queried.Rows) != 5 || !slices.Equal(queried.Columns, []string{"k", "k", "email"}) || fmt.Sprint(queried.Rows[0]) != "[1 30 [REDACTED]]" {
		t.Fatal(queried)
	}
	if r := call("db_schema", map[string]string{}, false); !strings.Contains(fmt.Sprint(r.Rows), "users") {
		t.Fatal(r)
	}
	if r := call("db_explain", map[string]string{"sql": "SELECT name FROM users"}, false); len(r.Rows) == 0 {
		t.Fatal(r)
	}
	if r := call("db_query", map[string]string{"sql": "SELECT 1", "database": "other"}, true); r.Code != "INVALID_ARGUMENTS" {
		t.Fatal(r)
	}
	if r := decode(run(0, "query", "--db", db, "--flight-db", ledger, "--sql", "SELECT name FROM users WHERE id=1")); fmt.Sprint(r.Rows) != "[[Alice]]" {
		t.Fatal(r)
	}
	if r := decode(run(2, "query", "--db", db, "--flight-db", ledger, "--sql", write)); r.Code != rejected.Code {
		t.Fatal(r)
	}
	event := run(0, "replay", "--flight-db", ledger, "--trace-id", rejected.Trace)
	if r := decode(event); r.Trace != rejected.Trace || r.Code != rejected.Code || r.Status != "DENIED" {
		t.Fatal(r)
	}
	suite := run(0, "replay", "--flight-db", ledger, "--export-policy-tests")
	for _, raw := range [][]byte{event, suite} {
		for _, secret := range []string{"private-needle", "users", "Alice", db, "alice@example.com"} {
			if strings.Contains(string(raw), secret) {
				t.Fatalf("event or export contained %q", secret)
			}
		}
	}
	cases := filepath.Join(dir, "cases.json")
	if err := os.WriteFile(cases, suite, 0600); err != nil {
		t.Fatal(err)
	}
	run(0, "check", "--cases", cases)
	if err := os.WriteFile(cases, bytes.ReplaceAll(suite, []byte(rejected.Code), []byte("WRONG")), 0600); err != nil {
		t.Fatal(err)
	}
	run(1, "check", "--cases", cases)
}
