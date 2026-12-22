# Delivery

- [x] Reproduce and repair legacy MCP handshake and per-test binary isolation.
- [x] Scope the design and write acceptance scenarios.
- [x] Red — run a real-binary contract and core tests before implementation.
- [x] Green — build the static policy, read-only engine, bounded result and recorder.
- [x] Green — connect CLI and isolated MCP handlers, replay and export.
- [x] Verify — vet, race, coverage, binary E2E, release builds and review.
- [x] Archive the change and link the durable design.

## Verification evidence

- The first E2E run failed on the absent check command. After implementation the full MCP sequence, CLI and offline case checks passed. Additional failing examples drove alias masking, empty arrays and no-argument schema calls.
- Both Go modules passed vet and race tests. The root module ran 44 packages. Coverage in core/flight was 88.4%. Three optional legacy Ollama cases skipped locally.
- All five release targets compiled with CGO disabled. A read-only smoke test on the seeded demo returned 100 rows in both queries and retained the distinct counts for user 7071. The source database checksum was unchanged.
- Review covered duplicate columns, dynamic LIMIT, masking, context cancellation, concurrent event creation, file aliasing, recorder failures and the legacy MCP handshake.
