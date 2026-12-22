// Package flight provides a model-free read-only SQLite policy engine,
// bounded query execution, output redaction, and local decision recording.
//
// Execution flow for a single request:
//
//	Query/Call -> handle -> decideAndExecute -> evaluate (AST policy)
//	                                        \-> queryReadOnly (RO pool + limits + scan)
//	                     \-> record (WAL flight.db; Fail-Closed if unavailable)
//
// Guarantees & non-goals:
//   - Only a single read-only SELECT (or read-only CTE) admitted by the rqlite/sql
//     AST allowlist may execute on the read-only connection pool.
//   - Every admitted or denied call writes one terminal metadata event without
//     storing raw SQL, parameters, result cells, or database paths.
//   - Redaction reduces accidental leakage of common PII patterns and column names,
//     but is NOT column-level authorization; always expose only trusted copies.
//   - Query timeouts are cooperative and rely on context cancellation.
package flight
