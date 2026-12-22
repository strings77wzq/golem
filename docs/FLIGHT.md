# Read-only SQLite and the flight recorder

Use `golem mcp` when another application already supplies the model. Give Golem a trusted local SQLite copy containing only data the caller may read. The process opens one database and exposes exactly three tools.

| Tool | Arguments | Response |
| --- | --- | --- |
| `db_schema` | `{}` | Table and column names |
| `db_query` | `{"sql":"SELECT id FROM users ORDER BY id"}` | Ordered columns and positional rows |
| `db_explain` | `{"sql":"SELECT id FROM users WHERE id=1"}` | SQLite query plan for an admitted SELECT |

## Try it locally

Use a fresh directory because `demo-db` replaces its destination. These commands need no API key or running model.

```sh
demo=$(mktemp -d)
golem demo-db "$demo/demo.db"
golem query --db "$demo/demo.db" --flight-db "$demo/flight.db" \
  --sql 'SELECT id, email FROM users ORDER BY id LIMIT 3'
golem check --sql 'SELECT COUNT(*) FROM orders'
```

Send a write to the read-only policy using the disposable demo database. Expect `READ_ONLY_MODE_VIOLATION` and exit code 2. Then inspect metadata and verify the sanitized example offline.

```sh
golem query --db "$demo/demo.db" --flight-db "$demo/flight.db" \
  --sql 'DELETE FROM users WHERE id=1' || test "$?" = 2
golem replay --flight-db "$demo/flight.db"
golem replay --flight-db "$demo/flight.db" --export-policy-tests > "$demo/cases.json"
golem check --cases "$demo/cases.json"
```

For one event, add `--trace-id ID` to replay. Without a trace, replay returns the 50 newest records. Replay never executes stored SQL. Only static denials that reproduce the same code after replacing identifiers and literals become cases. Other denials increase `skipped`. An empty suite fails verification.

## Integrate with a client

Start a stdio server with `golem mcp --db /absolute/path/copy.db`. Configure the client with the executable and argument array below. Existing `mcp-server` uses a separate, broader registry that may expose shell, filesystem or web tools. Select the new `mcp` command explicitly.

```json
{
  "command": "golem",
  "args": ["mcp", "--db", "/absolute/path/copy.db", "--flight-db", "/private/path/flight.db"]
}
```

The MCP result contains one text block of JSON. On failure `isError` is true. CLI `query` uses the same result format. SQL can also be supplied through stdin to `query` or `check` to avoid placing literals in the process arguments.

- Exit 0 means success. Offline `ALLOW` only covers the static policy.
- Exit 2 means a policy denial. The server keeps the session open.
- Exit 1 means a configuration, execution, recorder or suite verification failure.
- Inspect `status` and `truncated` before consuming rows. Column names may repeat. Index into `rows[i][j]` using `columns[j]`. SQL NULL is JSON null. The first 100 rows, 512 characters per cell and a 64 KiB result cap are maximums. `truncation_reason` reports rows, cells or bytes. Oversized individual values may fail at the driver.
- Treat returned rows and labels as untrusted. Common sensitive column names and value patterns are masked, as are blobs. Arbitrary derived expressions, metadata and encoded values can still reveal information. Supply a prefiltered copy when confidentiality matters.

## Operating limits

Only one SELECT admitted by the pinned SQLite parser and function allowlist can run. SQL input is limited to 32 KiB. Parameters, administrative SQL and DDL are unsupported. The driver opens the file with `mode=ro` and `query_only`. SQLite can still use WAL sidecars. The five-second query timeout is cooperative. This process cannot constrain clients with independent shell or file access.

By default `~/.golem/flight.db` stores local event metadata, hashed source paths and query text fingerprints, plus sanitized denial templates. It omits original statements, result rows and driver messages. Fingerprints reveal repeats and may be guessable. Protect the directory and its WAL sidecars. Use a separate recorder file per trust boundary. Rotate the file with the server stopped. No automatic expiry or tamper protection is provided. If an event cannot be recorded, Golem withholds the result.

See the [design and trust model](design.md) for extension criteria.
