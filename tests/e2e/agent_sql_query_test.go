package e2e

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/strings77wzq/golem/tests/e2e/helpers"
)

func TestAgent_SqlQueryHappyPath(t *testing.T) {
	fake := helpers.NewFakeOpenAIServer(t,
		helpers.ToolCallTurn("call_1", "sql_query", map[string]any{"sql": "SELECT COUNT(*) AS cnt FROM users"}),
		helpers.TextTurn("There are 5 users in the users table."),
	)

	binPath := helpers.BuildGolem(t)
	dbPath := helpers.SeedDemoDB(t)
	configPath := writeFakeOpenAIConfig(t, fake.URL())

	transcript, err := helpers.New(filepath.Join(t.TempDir(), "transcripts"), "agent_sql_query")
	if err != nil {
		t.Fatalf("create transcript: %v", err)
	}
	defer transcript.Close()

	cmd := exec.Command(binPath, "agent",
		"-c", configPath,
		"-M", "openai/fake-model",
		"--db", dbPath,
		"--json-events",
		"-m", "How many rows are in the users table?",
	)
	cmd.Dir = helpers.RepoRoot(t)

	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		t.Fatalf("golem agent failed: %v\nstdout: %s\nstderr: %s", err, stdout.String(), stderr.String())
	}

	_, _ = transcript.Write([]byte(stderr.String()))

	if !strings.Contains(stdout.String(), "5") {
		t.Errorf("expected stdout to mention count 5, got: %q", stdout.String())
	}

	events := parseJSONEvents(t, stderr.String())
	hasSQLQueryCall := false
	hasSQLQueryResult := false
	for _, evt := range events {
		if evt.Type == "tool_call" && evt.ToolName == "sql_query" {
			hasSQLQueryCall = true
		}
		if evt.Type == "tool_result" && evt.ToolName == "sql_query" {
			hasSQLQueryResult = true
			if !strings.Contains(evt.ToolOutput, "5") {
				t.Errorf("expected tool_result to contain count 5, got: %s", evt.ToolOutput)
			}
		}
	}

	if !hasSQLQueryCall {
		t.Error("expected at least one tool_call event with tool_name=sql_query")
	}
	if !hasSQLQueryResult {
		t.Error("expected at least one tool_result event with tool_name=sql_query")
	}
	if got := len(fake.Requests()); got != 2 {
		t.Errorf("expected 2 requests to fake LLM server, got %d", got)
	}
}
