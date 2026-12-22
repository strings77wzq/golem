# AGENTS.md — Golem Collaboration Context

> Read this file first when working in this repository. It defines Golem's 4-directory Go Infra
> layout, dependency DAG rules enforced by `internal/arch_test.go`, hard constraints, and coding standards.

---

## 1. Project Overview

**Golem** is a pure-Go (`CGO_ENABLED=0`) single-binary CLI pairing two clearly separated capabilities:

1. **Flight Recorder (`golem mcp`, `query`, `check`, `replay`, `demo-db`)**: Deterministic read-only SQLite MCP stdio server with AST policy checks, redaction, bounded results, and offline replayable policy regression tests.
2. **AI Agent Runtime (`golem agent`, `gateway`, `init`, `config`, `session`, `status`, `debug`, `version`)**: ReAct loop with SQLite/file/exec/search tools, Bubble Tea TUI, and OpenAI-compatible SSE HTTP gateway.

**Build constraint**: `CGO_ENABLED=0` static binary (Linux amd64/arm64, Darwin amd64/arm64, Termux ARM64).

---

## 2. Repository Layout (4 Top-Level Directories)

```text
golem/
├── cmd/golem/                  # Composition root: thin Cobra CLI + dependency wiring (main.go < 100 LOC)
├── internal/
│   ├── config/                 # Config layer: JSON + YAML v2 loading, defaults, validation
│   ├── log/                    # Structured slog logger + trace_id context propagation
│   ├── transport/              # Handler layer (protocol entrypoints)
│   │   ├── mcp/                #   MCP stdio server (wraps internal/flight only)
│   │   ├── http/               #   HTTP Gateway + SSE + auth/rate-limit middleware (package gateway)
│   │   └── tui/                #   Bubble Tea terminal UI (ONLY package allowed to import bubbletea)
│   ├── agent/                  # Service layer 1: ReAct loop, memBus, context budget/compactor, usage
│   ├── flight/                 # Service layer 2: read-only SQLite AST policy, engine, redaction, recorder
│   ├── tool/                   # Tool registry + subpackages (database, exec, file, think, websearch)
│   ├── client/                 # Client layer: outbound drivers & HTTP LLM clients
│   │   ├── llm/                #   LLMProvider/StreamingProvider + RetryProvider + openai, anthropic, ollama
│   │   └── db/                 #   SQLite driver (modernc.org/sqlite) + driver registry
│   ├── store/                  # Repo layer: Session model, MemoryStore, SQLiteStore
│   └── arch_test.go            # Enforces package DAG boundaries and Bubble Tea isolation
├── docs/                       # Only design.md + FLIGHT.md
└── tests/e2e/                  # Separate Go module: offline black-box E2E (httptest FakeOpenAIServer)
```

---

## 3. Enforced Dependency DAG (`internal/arch_test.go`)

All package dependencies must follow a strict unidirectional DAG (verified automatically on `go test ./internal`):

- **Leaves (zero repo imports)**: `internal/log`, `internal/config`, `internal/flight`, `internal/client/db`, `internal/tool`
- **Tool implementations**:
  - `internal/tool/{exec,file,think,websearch}` -> `internal/tool`
  - `internal/tool/database` -> `internal/client/db`, `internal/log`, `internal/tool`
- **Clients & Storage**:
  - `internal/client/llm/...` -> `internal/tool`
  - `internal/store` -> `internal/client/llm`
- **Services**:
  - `internal/agent` -> `internal/client/llm`, `internal/config`, `internal/log`, `internal/store`, `internal/tool`
- **Transports**:
  - `internal/transport/mcp` -> `internal/flight` **only**
  - `internal/transport/http` -> `internal/log`, `internal/store`
  - `internal/transport/tui` -> `internal/agent`
- **Composition Root**:
  - `cmd/golem` -> `internal/...`
- **External Black-Box Module**:
  - `tests/e2e` has its own `go.mod` and MUST NEVER import any root module package (`github.com/strings77wzq/golem/...`).

Whenever adding a new package under `internal/`, register its allowed dependencies explicitly in `internal/arch_test.go`.

---

## 4. Hard Constraints

| Constraint | Rule |
|---|---|
| **CGO** | `CGO_ENABLED=0` always. Pure Go SQLite via `modernc.org/sqlite`. |
| **LLMProvider interfaces** | MUST NOT alter method signatures of `LLMProvider` or `StreamingProvider` in `internal/client/llm/types.go`. |
| **Bubble Tea isolation** | `github.com/charmbracelet/bubbletea` (plus `bubbles`/`lipgloss`) is strictly confined to `internal/transport/tui`. Enforced by `internal/arch_test.go`. |
| **No Alt+key shortcuts** | Do not bind Alt+key shortcuts in TUI key handlers (Termux/Android compatibility). |
| **Tool sort order** | `tool.Registry.ListTools()` and `ListDefinitions()` must always sort alphabetically to preserve LLM KV-cache prefixes. |
| **Error handling** | Never panic in library code; wrap errors with `fmt.Errorf("context: %w", err)`. |
| **Structured logging** | Use `internal/log` (`slog`) with key-value fields and `trace_id` context propagation. Never log secrets or API keys. |

---

## 5. Key Interfaces

```go
// internal/client/llm/types.go
type LLMProvider interface {
    Chat(ctx context.Context, messages []Message, toolDefs []tool.ToolDefinition,
        model string, opts *ChatOptions) (*LLMResponse, error)
    Name() string
}

type StreamingProvider interface {
    LLMProvider
    ChatStream(ctx context.Context, messages []Message, toolDefs []tool.ToolDefinition,
        model string, opts *ChatOptions, onToken func(token string)) (*LLMResponse, error)
}
```

`RetryProvider` in `internal/client/llm/backoff.go` implements `StreamingProvider`: it streams tokens directly when `inner` supports streaming, retries transient failures only before the first emitted token, and falls back to `Chat` when `inner` only implements `LLMProvider`.

---

## 6. Common Commands

```bash
# Build static binary
CGO_ENABLED=0 go build -ldflags "-s -w" -trimpath -o build/golem ./cmd/golem

# Architecture boundaries & full unit/race suite
CGO_ENABLED=0 go vet ./...
go test -race -count=1 ./...

# Offline black-box E2E tests (uses FakeOpenAIServer + SQLite, zero Ollama required)
cd tests/e2e && go vet ./... && go test -v -count=1 -timeout=3m ./...

# Lint
golangci-lint run
```

---

## 7. Working Principles

- **Verification before completion**: Never report tests/builds passing without running them after your final edit and observing full output.
- **One pass, clean boundaries**: Keep `cmd/golem` as thin wiring only; place domain logic inside the appropriate `internal/` layer.
- **Conversational language**: Respond to the user in Simplified Chinese; keep code, comments, and commit messages in English.
