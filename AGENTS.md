# AGENTS.md — Golem AI Collaboration Context

> This file is the **first thing AI tools should read** when opening this repository.
> It contains the project context, architecture rules, hard constraints, and working principles
> that govern all AI-assisted development in this codebase.

---

## 1. Project Overview

**Golem** is a Go-native database AI agent. It connects to your databases (SQLite, PostgreSQL,
MySQL, Redis, Qdrant), understands schemas, and exposes query capabilities to AI agents via MCP.

Inspired by [PicoClaw](https://github.com/sipeed/picoclaw). Its purpose is:

1. **Database Agent**: A single binary that connects to your database, understands table schemas,
   and lets AI agents (Claude Code, Cursor, or any MCP-compatible agent) query your data in
   natural language — with safety controls (read-only default, WHERE enforcement, rollback SQL).
2. **AI Agent Runtime**: Multi-provider LLM support (OpenAI, Anthropic, DeepSeek, Kimi, GLM,
   MiniMax, Qwen, Ollama), tool calling, streaming output, session persistence, and a
   Bubble Tea TUI for interactive database exploration.

**Current stable version**: v0.9.1
**Target platform**: Linux amd64 + Android/Termux ARM64
**Build constraint**: `CGO_ENABLED=0` — pure Go, zero CGO dependencies, single static binary

---

## 2. Repository Layout

```
golem/
├── cmd/golem/         # Composition root — wires all layers; cobra CLI entry point
├── core/                  # Domain logic — agent, bus, config, providers, session, tools, usage
├── foundation/            # Infrastructure primitives — concurrency, logger, store, term
├── feature/               # Optional feature modules (wired into main.go via CLI flags)
│   ├── mcp/               # MCP via official go-sdk (stdio) — ✅ Wired, enabled via --mcp
│   ├── memory/            # Long-term memory with importance decay — ✅ Wired, enabled via --memory
│   ├── rag/               # RAG pipeline with BM25 + embeddings — ✅ Wired, enabled via --rag
│   ├── routing/           # Provider fallback routing — ✅ Wired, enabled via --routing
│   └── skills/            # Composable skill registry — ✅ Wired, enabled via --skills
├── internal/              # Internal adapters (only importable within this module)
│   ├── channels/cli/      # Plain readline-style interactive mode
│   ├── channels/tui/      # Bubble Tea TUI (auto-activated on TTY)
│   ├── channels/telegram/ # Telegram bot adapter
│   ├── gateway/           # HTTP gateway server with SSE streaming
│   ├── metrics/           # Prometheus-compatible metrics — ✅ Wired at /metrics endpoint
│   └── security/          # Auth middleware, rate limiting, command sandbox
├── openspec/              # AI development specification (read this too)
└── docs/                  # User guides, flight recorder design, and agent rules
```

---

## 3. Layer Dependency Rules

These rules are **enforced by Go's import system** and must never be violated.

```
cmd/         → imports ALL layers (composition root only)
internal/    → imports core/ + foundation/ only
core/        → imports foundation/ only (never internal/ or feature/)
feature/     → imports core/ + foundation/ only; wired into cmd/golem/ via adapters
foundation/  → imports stdlib only (zero project dependencies)
                 exceptions:
                   - github.com/mattn/go-isatty (CGO-free, used in term/detect.go for TTY detection)
                   - modernc.org/sqlite (pure Go SQLite, used in store/sqlite.go for session persistence)
```

**Forbidden cross-layer imports:**
- `foundation/` MUST NOT import `core/`, `internal/`, or `feature/`
- `core/` MUST NOT import `internal/`, `feature/`, or `cmd/`
- `feature/` MUST NOT import `internal/` or `cmd/`
- `internal/` MUST NOT import `feature/` or `cmd/`

**Circular imports are always wrong.** Use interfaces (ports) in `core/` to break any cycle.

---

## 4. Hard Constraints

| Constraint | Rule |
|---|---|
| **CGO** | `CGO_ENABLED=0` always. No CGO dependencies ever. Use `modernc.org/sqlite` for SQLite. |
| **LLMProvider interface** | MUST NOT modify the `LLMProvider` or `StreamingProvider` interface signatures in `core/providers/types.go`. All adapters must satisfy these interfaces without changes. |
| **Bubble Tea isolation** | Bubble Tea (`github.com/charmbracelet/bubbletea`) MUST be isolated to `internal/channels/tui/` only. No other package may import it. |
| **TUI options** | Use `tea.WithContext(ctx)` for context propagation. Do NOT use `WithoutMouseCellMotion` — it does not exist in v1.3.10. The default (no mouse option) is correct for Termux. |
| **No Alt+key shortcuts** | MUST NOT use Alt+key combinations in TUI keybindings — they break on Termux/Android. |
| **Error handling** | Return errors; never panic in library code. Always wrap: `fmt.Errorf("context: %w", err)`. |
| **No suppressed types** | Never use `as any` casts to silence type errors, `//nolint` without explanation, or empty catch-equivalent patterns. |

---

## 5. Key Interfaces (Do Not Modify Signatures)

```go
// core/providers/types.go — the LLM contract
type LLMProvider interface {
    Chat(ctx context.Context, messages []Message, toolDefs []tools.ToolDefinition,
        model string, opts *ChatOptions) (*LLMResponse, error)
    Name() string
}

type StreamingProvider interface {
    LLMProvider
    ChatStream(ctx context.Context, messages []Message, toolDefs []tools.ToolDefinition,
        model string, opts *ChatOptions, onToken func(token string)) (*LLMResponse, error)
}

// core/agent/agent.go — how channels talk to the agent
type MessageHandler interface {
    HandleMessage(ctx context.Context, sessionID string, message string) (string, error)
    HandleMessageStream(ctx context.Context, sessionID string, message string, tokens chan<- string) error
}

type Runner interface {
    Start(ctx context.Context)
}
```

---

## 6. Architecture Decision Log (Critical WHYs)

### Why `feature/` modules are wired via CLI flags (not imported by default)
`feature/` packages are **optional extensions** — complete, tested, but enabled only when explicitly specified via CLI flags. This design:
1. Keeps the core binary lightweight when features are not needed
2. Avoids coupling the core agent to optional dependencies
3. Maintains backward compatibility for existing users
4. Follows the open/closed principle: new features can be added without modifying core code

All feature wiring must be done in `cmd/golem/` (composition root) via adapter layers. `core/` and `internal/` must never directly import `feature/` packages.

### Why tools are always sorted alphabetically in the registry
`ListTools()` / `ListDefinitions()` always return tools in alphabetical order. This is
**intentional and critical**: it maximizes LLM KV-cache reuse across requests. If tool order
changes between calls, the LLM cannot reuse its cached prefix, which increases latency and cost.

### Why streaming uses `canStream := ok && streamFinal && len(toolDefs) == 0`
Streaming is disabled when tools are available because mid-stream tool calls would require
buffering the entire stream to parse JSON tool-call arguments, eliminating any latency benefit.
The streaming contract only applies to final text responses. After any tool-use turn, the agent
falls back to `Chat()` (non-streaming) for the final answer, then delivers it as one token chunk.

### Why `waitNextToken` uses recursive Cmd in Bubble Tea
Bubble Tea follows the Elm architecture: side effects are values (`tea.Cmd`), not callbacks.
`waitNextToken` returns a `tea.Cmd` that blocks on `<-tokens`; when a token arrives, it emits
a `tokenMsg`, triggering `Update`, which then calls `waitNextToken` again. This creates a
**recursive Cmd chain** — the idiomatic Bubble Tea way to consume a channel without goroutines
or timers inside `Update`.

### Why `bufio.Reader` in `onboard.go` instead of `fmt.Scan`
`bufio.Reader.ReadString('\n')` handles the full line including spaces and special characters
robustly. `fmt.Scan` stops at whitespace, which would break API key input that contains spaces.

---

## 7. Streaming Architecture

```
TUI (tui.go)                    Agent (loop.go)
┌──────────────┐                ┌──────────────────────────────┐
│ handleKey    │                │ HandleMessageStream          │
│ (KeyEnter)   │                │  └─ processMessage           │
│   │          │                │       └─ invokeProvider      │
│   ├─ startStream ─────────────►         (StreamingProvider?) │
│   │  goroutine │  tokens chan  │           │                  │
│   │            ◄──────────────┤  onToken(tok) → tokens <- tok│
│   └─ waitNextToken            │                              │
│      (recursive Cmd)          │ close(tokens) on return      │
└──────────────┘                └──────────────────────────────┘
```

- `tokens` is a `chan string` with buffer 64 (TUI) or 32 (gateway)
- `HandleMessageStream` always `defer close(tokens)` — consumers range over it safely
- Non-streaming fallback: if `streamed==false` after processing, entire content is sent as one token

---

## 8. Current Project State

| Metric | Value |
|---|---|
| Version | v0.9.1 |
| Packages | 41 |
| Test coverage | 82.5% |
| CI status | ✅ Green |
| Go version | 1.25+ |
| Active channels | CLI, TUI, HTTP Gateway, Telegram |
| Providers wired | OpenAI, Anthropic, DeepSeek, Kimi, GLM, MiniMax, Qwen, Ollama |
| TUI commands | /tools, /new, /sessions, /model, /compact, /clear, /fork, /help, /quit |
| Features | Debug tools, Config validate, YAML v2, LLM compaction, RetryProvider, BM25+RRF, Provider Registry, Auto-compaction, Routing, Health Checks, Security Headers, Audit Logging, Prometheus Metrics, Structured Logging with trace_id |

---

## 9. Working Principles

### CRITICAL: Development Workflow Gate (MANDATORY)

**Every implementation task MUST follow this workflow. No exceptions.**

```
Brainstorm → Spec → TDD → Verify → Review → Archive
```

**Hard Gate Rules:**

1. **Before writing ANY code**: You MUST have written a spec document first
2. **Before writing ANY test**: You MUST have a spec with acceptance criteria
3. **Before claiming completion**: You MUST have run verification and have evidence
4. **Before moving to next task**: You MUST have archived the spec

**If you catch yourself about to write code without a spec, STOP. Write the spec first.**

**Exceptions (only these allow skipping brainstorm):**
- Trivial one-line fixes with no architectural impact
- Typo corrections
- Import reordering

**Everything else requires the full workflow.**

### Thinking Methodology (Mandatory)

Every significant interaction **must** pass through three thinking lenses. This is not optional.

**First Principles** — Before any implementation or recommendation:
- "What do I KNOW vs what am I ASSUMING?" — separate facts from inference
- "Why does this need to exist?" — challenge the requirement itself
- "What is the fundamental constraint?" — find the real bottleneck, not symptoms

**Reverse Thinking** — Before any plan approval or significant change:
- "How could this completely fail?" — enumerate failure modes, then prevent them
- "If this ships and breaks at 3am, what went wrong?" — pre-mortem
- "What would make the opposite true?" — inversion reveals hidden assumptions

**Systems Thinking** — Before any multi-file or architectural change:
- "What else changes when this changes?" — map the ripple effects
- "What feedback loops does this create?" — second-order consequences
- "Who are the invisible stakeholders?" — things that depend on this without being obvious

### Other Principles

- **Path optimization**: If you see a better path than what was described, say so explicitly.
  Don't silently implement an inferior approach.
- **One pass, no partial state**: Fix everything in one pass. Never leave the codebase in a
  broken or inconsistent intermediate state.
- **Chinese for conversation**: All conversational responses to the user in this project are
  in Chinese (Simplified). Code, comments, and commit messages remain in English.
- **Parallel agent delegation**: Use background `task()` calls with `run_in_background=true`
  for independent exploration (explore/librarian agents). Collect results via `background_output`
  after the system notification fires. Do NOT block on results — end the response and wait.

### Logging Guidelines

**When writing new code, use structured logging:**

1. **Tool executions**: Use `logger.LogToolCall(log, toolName, duration, err)`
2. **HTTP handlers**: Use `logger.LogHTTPRequest(log, method, path, status, duration)`
3. **Errors**: Use `logger.LogError(log, err, "message", "key", "value")`
4. **Component identification**: Pass `logger.WithComponent(logger.ComponentXxx)` at construction

**Forbidden patterns:**
- ❌ `fmt.Print` / `fmt.Println` for logging (use logger)
- ❌ Unstructured log messages (always use key-value pairs)
- ❌ Logging sensitive data (API keys, passwords, tokens)

**Trace ID propagation:**
- Gateway handlers generate trace_id via `logger.NewTraceID()` and inject into context
- Agent loop uses trace_id for cross-component request correlation
- All log entries include `trace_id` field automatically via context propagation

---

## 10. Common Commands

```bash
# Build (pure Go, Termux-compatible)
CGO_ENABLED=0 go build -ldflags "-s -w" -trimpath -o build/golem ./cmd/golem

# Or via Makefile
make build

# Run all tests
go test ./...

# Race detector
go test -race ./...

# Vet
go vet ./...

# Lint (requires golangci-lint)
golangci-lint run

# First-run setup wizard
./build/golem init

# Start TUI agent
./build/golem agent

# One-shot query
./build/golem agent -m "Hello"

# Start HTTP gateway (port 18790)
./build/golem gateway
```

---

## 11. How to Add a New LLM Provider

1. Create `core/providers/<vendor>/vendor.go` implementing `LLMProvider` (and optionally
   `StreamingProvider`).
2. Register in `cmd/golem/main.go`:`registerProviders()` — add a `case "vendor":` block.
3. Add a preset entry in `cmd/golem/onboard.go`:`providerPresets` if it has a
   well-known API base URL.
4. Add at least one test in `core/providers/<vendor>/vendor_test.go`.
5. Do **not** modify `LLMProvider` or `StreamingProvider` interface signatures.

## 12. How to Add a New Tool

1. Create `core/tools/<toolname>/<toolname>.go` implementing the `tools.Tool` interface.
2. Register in `cmd/golem/main.go`:`buildToolRegistry()`.
3. Return a meaningful `ToolResult.ForUser` string for user-visible output; put the LLM context
   in `ToolResult.ForLLM`.
4. Add tests — tools are pure functions and should be unit-tested without a real agent.

## 13. MCP Module Rules (Wired)
**MUST ALWAYS FOLLOW THESE RULES WHEN MODIFYING MCP MODULE:**
1. All MCP logic must remain in `feature/mcp/` — no MCP code allowed in core/ or internal/
2. The protocol layer is provided by `github.com/modelcontextprotocol/go-sdk` (v1.7.0) — never hand-roll JSON-RPC
3. MCP servers are only supported via STDIO mode (HTTP mode is planned but not implemented)
4. MCP tools must be registered into the global tool registry with `mcp_` prefix to avoid name conflicts
5. MCP configuration must accept both JSON string and JSON file path via `--mcp` flag
6. MCP servers must be started lazily only when the feature is enabled via flag
7. External tool names must be sanitized (identifier charset, ≤64 chars) before registry registration

## 14. RAG Module Rules (Wired)
**MUST ALWAYS FOLLOW THESE RULES WHEN MODIFYING RAG MODULE:**
1. All RAG logic must remain in `feature/rag/` — no RAG code allowed in core/ or internal/
2. RAG supports two input modes: directory path (auto-index all text files) and JSON document list
3. The `rag_retrieve` tool must be registered only when RAG is enabled via `--rag` flag
4. Default similarity search uses BM25 + cosine similarity (no external embedding dependencies by default)
5. Embedding providers must be optional and configurable without breaking the pure Go constraint

## 15. Skills Module Rules (Wired)
**MUST ALWAYS FOLLOW THESE RULES WHEN MODIFYING SKILLS MODULE:**
1. All Skills logic must remain in `feature/skills/` — no Skills code allowed in core/ or internal/
2. Built-in skills are registered automatically when enabled via `--skills` comma-separated list
3. Skills are exposed as LLM-callable tools with proper JSON schema parameter definitions
4. New built-in skills must be added to `feature/skills/builtins/` and registered in the skill registry
5. Skills must not have side effects on the core agent state — they operate on input/output only

## 16. How to Wire a New Feature Module
Follow this standard process when wiring a new feature module from `feature/`:
1. Create an adapter file in `cmd/golem/<feature>-adapter.go` to isolate wiring logic
2. Add a CLI flag in `cmd/golem/main.go` to enable/disable the feature (disabled by default)
3. Register any feature-provided tools into the global tool registry only when the flag is enabled
4. Inject feature dependencies into the agent context via the composition root only
5. Do NOT modify core/ or internal/ code to support the feature — use interfaces to decouple
6. Update documentation, changelog, and AGENTS.md with the new feature rules and usage
7. Ensure all existing tests pass without modification

## Agent skills

### Issue tracker

GitHub Issues (`gh` CLI). See `docs/agents/issue-tracker.md`.

### Triage labels

Default vocabulary: `needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`. See `docs/agents/triage-labels.md`.

### Domain docs

Single-context. See `docs/agents/domain.md`.
