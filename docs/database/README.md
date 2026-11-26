# Auction database schema v0.6

Schema v0.6 adds email verification tokens to v0.5 authentication sessions and the team-approved v0.4 design from **2026-11-23**.

- `schema-design.md` describes the current design and retains the frozen v0.4 decision log.
- `erd.md` shows the current relationships.
- `schema.sql` is the current 15-table PostgreSQL reference. The v0.4 and v0.5 DDL precedes the v0.6 section.
- [Migration 000001](../../backend/migrations/000001_initial_schema.up.sql) is the executable v0.4 baseline. [Migration 000002](../../backend/migrations/000002_sessions.up.sql) adds sessions. [Migration 000003](../../backend/migrations/000003_email_verification_tokens.up.sql) adds verification tokens.

Apply schema changes through versioned migrations. The disposable [migration smoke test](../../backend/migration-tests/smoke-test.sh) checks all three versions, their constraints, and independent rollback. The v0.6 rollback check verifies retention of users, sessions, listings, auctions, and bids.
