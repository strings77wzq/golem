## ADDED Requirements

### Requirement: Isolated read-only MCP endpoint

The binary SHALL expose only db_schema, db_query and db_explain on golem mcp --db, and SHALL leave legacy mcp-server usable.

#### Scenario: Real stdio session
- **WHEN** an initialized client lists tools, requests a mutation, then queries the fixture
- **THEN** the list exactly matches the three tools, the denial has isError and a stable code, and the subsequent query succeeds with the original rows

### Requirement: Deterministic query and offline decisions

The CLI and MCP SHALL share a single SELECT policy and reject invalid or unsupported SQL by default.

#### Scenario: Fail closed
- **WHEN** the input is empty, malformed, stacked, administrative, mutating, parameterized or invokes an unsupported function
- **THEN** check and query return the same denial code with CLI exit 2 and no driver error text
- **AND** a missing database is never created and even a direct write on the reader fails

#### Scenario: Complete and bounded results
- **WHEN** duplicate columns, NULL, dynamic LIMIT, offsets, N and N+1 rows, long Unicode values or sensitive data appear
- **THEN** return ordered positional values, honor smaller limits, mask sensitive cells, report truncation truthfully and emit valid JSON within 64 KiB
- **AND** a timeout or cursor failure returns an error without partial rows

### Requirement: Privacy-preserving flight events

The service SHALL record one terminal event before responding to each admitted tool invocation or online query and SHALL fail closed on recorder errors.

#### Scenario: Replay and policy regression
- **WHEN** a user looks up a trace after a denial and exports policy cases
- **THEN** the event includes the decision, policy version, operation, pseudonymous database and query identifiers, counts and duration, without raw SQL, rows, paths or driver errors
- **AND** the sanitized cases reproduce their denial codes offline, mismatches and empty suites fail, and unreproducible cases are counted as skipped

#### Scenario: Unavailable or aliased storage
- **WHEN** a recorder is unavailable or aliases the input database
- **THEN** reject the operation without returning data or initializing recorder tables in the input
