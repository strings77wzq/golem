# Golem

[![CI](https://github.com/strings77wzq/golem/actions/workflows/ci.yml/badge.svg)](https://github.com/strings77wzq/golem/actions/workflows/ci.yml)
[![Go Report Card](https://goreportcard.com/badge/github.com/strings77wzq/golem)](https://goreportcard.com/report/github.com/strings77wzq/golem)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)
[![Go Version](https://img.shields.io/badge/Go-1.25+-blue.svg)](https://go.dev/)
[![Latest Release](https://img.shields.io/github/v/release/strings77wzq/golem)](https://github.com/strings77wzq/golem/releases)
[English](#golem) · [简体中文](#中文说明)

**A pure-Go, single-binary SQLite Flight Recorder (MCP) and AI Agent Runtime.** Give coding assistants deterministic read-only access to a local SQLite copy with offline policy regression testing — or run an interactive CLI/TUI agent and OpenAI-compatible HTTP gateway.

## Quick start

```sh
go install github.com/strings77wzq/golem/cmd/golem@latest
demo=$(mktemp -d)
golem demo-db "$demo/demo.db"
golem query --db "$demo/demo.db" --flight-db "$demo/flight.db" --sql 'SELECT id, email FROM users ORDER BY id LIMIT 3'
golem replay --flight-db "$demo/flight.db"
```

Out-of-the-box agent sanity check (works with zero API keys via the built-in `mock` echo provider):

```sh
golem agent --no-tui -m "Hello"
```

[SQLite Flight Walkthrough](docs/FLIGHT.md) · [Architecture & Design](docs/design.md)

---

## Command Groups

### 1. Flight Recorder (`golem mcp`, `query`, `check`, `replay`, `demo-db`)

Expose a read-only SQLite copy over MCP stdio with deterministic AST validation, redaction, bounded output, and local flight event recording:

```json
{
  "command": "golem",
  "args": ["mcp", "--db", "/absolute/path/myapp.db"]
}
```

The MCP endpoint exposes only three read-only tools: `db_schema`, `db_query`, and `db_explain`.

### 2. AI Agent Runtime (`golem agent`, `gateway`, `init`, `config`, `session`, `status`, `debug`)

```sh
golem init                                  # Configure provider (OpenAI, Anthropic, DeepSeek, Ollama, etc.)
golem agent --db ./myapp.db -m "Summarize orders"
golem gateway --addr 127.0.0.1:18790        # OpenAI-compatible HTTP + SSE streaming gateway
```

---

## Architecture

Golem uses a 4-directory Go Infra layout with a strict unidirectional DAG verified by [`internal/arch_test.go`](internal/arch_test.go):

```text
golem/
├── cmd/golem/                # Thin CLI entrypoint & wiring (main.go < 100 LOC)
├── internal/
│   ├── config/               # Config layer: JSON + YAML loader, defaults, validation
│   ├── log/                  # Structured log/slog + trace_id context propagation
│   ├── transport/            # Handler layer: external protocol entrypoints
│   │   ├── mcp/              #   Read-only SQLite MCP stdio server
│   │   ├── http/             #   HTTP Gateway + SSE streaming + OpenAI-compatible API
│   │   └── tui/              #   Bubble Tea interactive terminal UI (isolated here only)
│   ├── agent/                # Service layer 1: ReAct loop, bus, context budget & compactor
│   ├── flight/               # Service layer 2: SQLite AST read-only guard, redaction, recorder
│   ├── tool/                 # Agent tool registry + file, exec (+ sandbox), think, websearch, database
│   ├── client/               # Client layer: outbound HTTP/DB drivers
│   │   ├── llm/              #   OpenAI, Anthropic, Ollama HTTP clients + RetryProvider (streaming & sync)
│   │   └── db/               #   Pure-Go SQLite driver (modernc.org/sqlite)
│   └── store/                # Repo layer: Session persistence (SQLiteStore + MemoryStore)
├── docs/                     # design.md + FLIGHT.md
└── tests/e2e/                # Separate Go module: offline black-box E2E (FakeOpenAIServer, 0 Ollama)
```

---

## Supported LLM Providers

Two core HTTP protocol adapters (`openai` and `anthropic`) plus local `ollama`:

| Protocol | Adapter | Providers |
|----------|---------|-----------|
| **OpenAI-compatible** | `internal/client/llm/openai` | OpenAI, DeepSeek, Moonshot (Kimi), GLM, MiniMax, Qwen, MiMo, custom endpoints via `api_base` |
| **Anthropic** | `internal/client/llm/anthropic` | Anthropic Claude |
| **Ollama** | `internal/client/llm/ollama` | Local Ollama HTTP endpoint |

---

## Gateway API

| Method | Path | Description |
|--------|------|-------------|
| GET | `/health` | Health check |
| GET | `/api/version` | Version info |
| POST | `/api/chat` | Synchronous chat |
| POST | `/api/chat/stream` | SSE streaming chat |
| POST | `/v1/chat/completions` | OpenAI-compatible chat completions (streaming & sync) |
| GET | `/v1/models` | List configured models |
| GET | `/api/sessions/{id}/export` | Export session JSON |
| POST | `/api/sessions/import` | Import session JSON |

---

## Testing

```bash
CGO_ENABLED=0 go vet ./...
go test -race -count=1 ./...
make e2e         # Full offline black-box E2E suite (FakeOpenAIServer + SQLite MCP, zero skips)
make e2e-flight  # SQLite flight recorder & MCP binary contracts only
```

---

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for guidelines.
- `CGO_ENABLED=0` static binary compilation is mandatory across `linux` and `darwin`.
- Layer dependencies are verified automatically by `internal/arch_test.go`.

## License

MIT License — see [LICENSE](LICENSE) and [THIRD_PARTY_LICENSES](THIRD_PARTY_LICENSES).

---

## 中文说明

Golem 是一个纯 Go（`CGO_ENABLED=0`）单二进制工具，采用贴近 Go Infra 实践的 **4 目录分层架构**（`cmd/`、`internal/`、`docs/`、`tests/`），兼顾两条清晰能力线：

1. **只读 SQLite 飞行记录仪（`golem mcp` / `query` / `check` / `replay`）**：无需 API Key 或本地模型，为编码助手提供确定的只读 SQLite AST 护栏、脱敏与离线策略回归测试。
2. **AI Agent 运行时（`golem agent` / `golem gateway`）**：支持 ReAct 工具调度、终端 TUI（Bubble Tea 严格隔离在 `internal/transport/tui`）、OpenAI 兼容 HTTP/SSE 网关与本地 SQLite 会话持久化。

```sh
demo=$(mktemp -d)
golem demo-db "$demo/demo.db"
golem query --db "$demo/demo.db" --flight-db "$demo/flight.db" --sql 'SELECT id, email FROM users ORDER BY id LIMIT 3'
golem replay --flight-db "$demo/flight.db"
```

- [架构设计与分层规范](docs/design.md)
- [只读 SQLite MCP 使用指南](docs/FLIGHT.md)
- [离线黑盒 E2E 测试说明](tests/e2e/README.md)
