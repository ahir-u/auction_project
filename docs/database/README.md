# Auction database — approved v0.4 baseline

This directory contains the team-approved database design from **2026-11-23**:

- `schema-design.md` — rationale, roles, business rules, transactional invariants, and deferred decisions.
- `erd.md` — Mermaid conceptual ERD.
- `schema.sql` — approved PostgreSQL DDL reference (13 tables; includes indexes, constraints, functions, and triggers).

## How to use these files

1. **Treat v0.4 as frozen design input.** `schema.sql` is a reference specification, not an executed migration or a substitute for a migration runner.
2. Generate versioned migration(s) from the DDL without silently changing its semantics. Document any necessary differences caused by migration tooling and request review for proposed design changes.
3. Once implemented, **versioned migrations are the executable database history**. Keep the design documentation aligned; never silently rewrite an already-applied migration. Use new migrations and a documented design revision for subsequent changes.
4. Verify `up`, `down`, then `up` against a disposable PostgreSQL database running the project's supported version. Do not execute destructive rollback on the existing development database.
5. Test core database constraints in addition to successful table creation. See `schema-design.md` §10.

## Scope

The approved executable design covers the English-auction MVP. Other formats are represented as future values but their business logic is **not** implemented. This directory does not include application endpoints, authentication implementations, background workers, or payment flows.

## Git/workflow boundary

All integration work belongs on a new feature branch; never modify `main`, create a PR, or merge on the user's behalf. Keep local-only `AGENTS.md` and `CLAUDE.md` untracked.
