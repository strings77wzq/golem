# SQLite read-only access and flight recorder

A coding assistant needs bounded SQL access to one operator-selected database. Operators need an explanation for a denied request and a reproducible policy test without retaining business data.

Ship a separate SQLite-only MCP endpoint, JSON CLI, static checker and local recorder in v0.11.0. Keep legacy commands available during migration. Limit the new surface to schema, query and explain. No model, shell, write pool or remote service is required. Reject incomplete or unrecorded success.

Defer multi-dialect support, write approval, compensating transactions and interactive dashboards until their trust and failure models have dedicated specifications.
