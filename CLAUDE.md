# CLAUDE.md

Read [`AGENTS.md`](AGENTS.md) for architecture rules, layer boundaries, and hard constraints (`CGO_ENABLED=0`, Bubble Tea isolation, structured logging).

- **v0.11.0 Read-only SQLite MCP & Flight Recorder**: [`docs/design.md`](docs/design.md) · [`docs/FLIGHT.md`](docs/FLIGHT.md)
- **Active OpenSpec change**: [`openspec/changes/archive/2026-12-22-v2-db-flight-recorder/`](openspec/changes/archive/2026-12-22-v2-db-flight-recorder/specs/readonly-recorder/spec.md)

## Verified Commands

```sh
make build       # CGO_ENABLED=0 static binary -> build/golem
make vet         # go vet ./...
make test        # go test ./... -v -race
make e2e-flight  # offline SQLite & MCP binary contracts (no Ollama needed)
```
