# `tests/e2e` — Offline Black-box Behavioural Tests

`tests/e2e` exercises the compiled `golem` binary as a black box across CLI commands (`mcp`, `query`, `check`, `replay`, `agent`, `gateway`), HTTP/SSE streaming, and MCP JSON-RPC over stdio.

## Why a separate Go module?

`tests/e2e/go.mod` is intentionally isolated from the root module so that:

- E2E tests **cannot** import `internal/...` or `cmd/...` packages from the root module.
- Production `go.mod` stays completely free of E2E harness helpers.

## Zero External Dependencies (FakeOpenAIServer)

No Ollama daemon, API keys, or network access is required:

- **Flight Recorder / MCP tests** (`flight_test.go`, `mcp_protocol_test.go`) open disposable seeded SQLite databases via `golem mcp`, `golem query`, `golem check`, and `golem replay`.
- **Agent / Gateway tests** (`agent_sql_query_test.go`, `safety_gate_test.go`, `streaming_test.go`) run `helpers.NewFakeOpenAIServer` — a local `httptest.Server` implementing `POST /v1/chat/completions` with scripted tool-calling turns and multi-chunk SSE responses.

All tests run deterministically with zero `t.Skip`s.

## Running locally

From the repository root:

```bash
make e2e         # build CGO_ENABLED=0 binary + run full offline suite (0 skips)
make e2e-flight  # run SQLite flight recorder & MCP protocol contracts only
```

Direct invocation:

```bash
cd tests/e2e && go vet ./... && go test -v -count=1 -timeout=3m ./...
```

## Transcripts

Agent E2E tests capture `--json-events` stderr output through `helpers/transcript.go` and scrub API keys / Bearer tokens automatically via `helpers/redact.go`.
