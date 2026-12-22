package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentModelNotFound(t *testing.T) {
	configPath := newTempConfigPath(t)
	writeConfigFile(t, configPath, newTestConfig())

	_, stderr, err := executeRootCommand(t, "-c", configPath, "agent", "-M", "nonexistent", "-m", "hello")
	if err == nil {
		t.Fatal("expected error for nonexistent model")
	}
	if !strings.Contains(stderr, "not found") {
		t.Errorf("expected 'not found' in error, got: %s", stderr)
	}
}

func TestAgentMalformedConfig(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(configPath, []byte("{bad json"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err := executeRootCommand(t, "-c", configPath, "agent", "-m", "hello")
	if err == nil {
		t.Fatal("expected error for malformed JSON config")
	}
}

func TestAgentMissingConfigUsesEchoDefault(t *testing.T) {
	configPath := newTempConfigPath(t) // does not exist
	stdout, _, err := executeRootCommand(t, "-c", configPath, "agent", "--no-tui", "-m", "hello")
	if err != nil {
		t.Fatalf("expected missing config to use default echo provider, got error: %v", err)
	}
	if !strings.Contains(stdout, "[mock] hello") {
		t.Fatalf("expected echo output containing '[mock] hello', got %q", stdout)
	}
}

func TestAgentContinueNoSession(t *testing.T) {
	configPath := newTempConfigPath(t)
	writeConfigFile(t, configPath, newTestConfig())

	_, stderr, err := executeRootCommand(t, "-c", configPath, "agent", "--continue", "nonexistent", "-m", "hello")
	if err == nil {
		t.Fatal("expected error for nonexistent session")
	}
	if !strings.Contains(stderr, "not found") {
		t.Errorf("expected 'not found' in error, got: %s", stderr)
	}
}

func TestAgentNoInputNoTTY(t *testing.T) {
	configPath := newTempConfigPath(t)
	writeConfigFile(t, configPath, newTestConfig())

	_, _, err := executeRootCommand(t, "-c", configPath, "agent")
	if err == nil {
		return
	}
}

func TestAgentCommandHasAllFlags(t *testing.T) {
	cmd := newAgentCommand()
	expectedFlags := []string{"message", "model", "continue", "no-tui", "db", "sandbox", "json-events"}
	for _, name := range expectedFlags {
		if flag := cmd.Flags().Lookup(name); flag == nil {
			t.Errorf("expected flag %q to be defined", name)
		}
	}
}

func TestAgentJsonEventsFlag(t *testing.T) {
	cmd := newAgentCommand()
	flag := cmd.Flags().Lookup("json-events")
	if flag == nil {
		t.Fatal("expected --json-events flag to be defined")
	}
	if flag.DefValue != "false" {
		t.Errorf("expected --json-events default to be false, got %q", flag.DefValue)
	}
}

func TestGatewayCommandFlags(t *testing.T) {
	cmd := newGatewayCommand()
	for _, name := range []string{"addr", "no-tools", "auth-token", "rate-limit"} {
		if flag := cmd.Flags().Lookup(name); flag == nil {
			t.Errorf("expected gateway flag %q to be defined", name)
		}
	}
}
