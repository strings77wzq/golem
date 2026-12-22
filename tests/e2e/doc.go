// Package e2e holds deterministic, offline black-box tests that exercise the
// compiled Golem binary against local SQLite files and an in-process HTTP mock
// OpenAI server (FakeOpenAIServer) — zero Ollama or external network required.
//
// Architectural rule: this module MUST NOT import any package whose path begins
// with "github.com/strings77wzq/golem/" — every test observes Golem exclusively
// through its compiled CLI binary, HTTP gateway, and MCP stdio JSON-RPC surface.
//
// Agent and gateway tests script deterministic tool-calling and SSE streaming
// turns via helpers.FakeOpenAIServer so all E2E tests execute reliably offline
// with zero skipped cases.
package e2e
