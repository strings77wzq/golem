# CLAUDE.md

Read [`AGENTS.md`](AGENTS.md) for the 4-directory Go Infra architecture (`cmd/`, `internal/`, `docs/`, `tests/`), unidirectional DAG rules enforced by [`internal/arch_test.go`](internal/arch_test.go), and hard constraints (`CGO_ENABLED=0`, Bubble Tea isolation in `internal/transport/tui`, structured logging).

- **Design & Trust Model**: [`docs/design.md`](docs/design.md)
- **Read-only SQLite MCP & Flight Recorder**: [`docs/FLIGHT.md`](docs/FLIGHT.md)

## Verified Commands

```sh
make build       # CGO_ENABLED=0 static binary -> build/golem
make vet         # CGO_ENABLED=0 go vet ./...
make test        # go test -race -count=1 ./...
make e2e         # offline black-box E2E suite (FakeOpenAIServer, zero skips)
make e2e-flight  # offline SQLite flight recorder & MCP binary contracts
```
