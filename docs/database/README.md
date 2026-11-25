# Auction database schema v0.5

Schema v0.5 adds server-side authentication sessions to the team-approved v0.4 design from **2026-11-23**.

- `schema-design.md` describes the design and retains the frozen v0.4 decision log.
- `erd.md` shows the current relationships.
- `schema.sql` is the current 14-table PostgreSQL reference, with the original 13-table DDL preserved before the v0.5 section.
- [Migration 000001](../../backend/migrations/000001_initial_schema.up.sql) remains the executable v0.4 baseline. [Migration 000002](../../backend/migrations/000002_sessions.up.sql) adds sessions.

Apply schema changes through versioned migrations. Use the reference SQL to compare the resulting schema. The disposable [migration smoke test](../../backend/migration-tests/smoke-test.sh) checks both versions, the original auction constraints, and whether rolling back sessions preserves v0.4 data.
