# Auction database schema v0.7

Schema v0.7 adds orders and sandbox payment attempts to the v0.6 schema and the team-approved v0.4 design from **2026-11-23**.

- `schema-design.md` describes the current design and retains the frozen v0.4 decision log.
- `erd.md` shows the current relationships.
- `schema.sql` is the current 17-table PostgreSQL reference. Version markers identify each addition.
- [Migration 000001](../../backend/migrations/000001_initial_schema.up.sql) is the executable v0.4 baseline. [Migration 000002](../../backend/migrations/000002_sessions.up.sql) adds sessions. [Migration 000003](../../backend/migrations/000003_email_verification_tokens.up.sql) adds verification tokens. [Migration 000004](../../backend/migrations/000004_orders_payments.up.sql) creates orders and payments and backfills historical winners.

Apply schema changes through versioned migrations. The disposable [migration smoke test](../../backend/migration-tests/smoke-test.sh) compares all four versions with their schemas and checks constraints, backfill, and rollback. Payment history prevents rolling back v0.7. The v0.6 rollback check verifies retention of users, sessions, listings, auctions, and bids.
