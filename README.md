# Auction Project

## Local development

### Frontend only

Start from the repository root with Node.js 22.12 or newer and npm.

```sh
cd front-end
npm ci
npm run dev
```

Open the URL printed by Vite, usually http://localhost:5173. The lockfile includes `react-router-dom`, so `npm ci` installs it with the other dependencies. Use the full-stack setup below when you need the Go API or PostgreSQL.

### Full stack with Docker Compose

Run these commands from the repository root with Docker Engine and the Docker Compose plugin. On Windows, enable Docker Desktop integration for Ubuntu and run Compose from WSL2. Keep the checkout on the WSL filesystem and use a WSL-side editor for file watching.

```sh
cp -n .env.example .env
```

Set `POSTGRES_PASSWORD` in the ignored `.env` to a password used only for local development. For a new database, apply the [database migrations](#database-migrations) before starting the full stack.

```sh
docker compose config --quiet
docker compose up -d --build --wait
curl -fsS http://localhost:5173/api/health
curl -fsS http://localhost:5173/api/ready
```

Open http://localhost:5173. The frontend container runs `npm run dev`, and Vite forwards `/api` to Go. `GET /api/health` reports liveness with HTTP 200 and `{"status":"ok"}`. `GET /api/ready` checks PostgreSQL and returns HTTP 200 with `{"status":"ready"}` or HTTP 503 with `{"status":"not_ready"}`.

Compose waits for PostgreSQL's health check before starting Go. The backend uses `PGHOST=db`, `PGPORT=5432`, and `PGSSLMODE=disable` on the local Compose network. Compose sets `PGDATABASE`, `PGUSER`, and `PGPASSWORD` from `POSTGRES_DB`, `POSTGRES_USER`, and `POSTGRES_PASSWORD`. The backend verifies its own connection before serving HTTP and exits with a startup error if verification fails.

Edits under `front-end/src/` and `front-end/public/` reach Vite through read-only bind mounts. If the editor fails to trigger updates, set `DEV_WATCH_POLLING=1` in `.env` and run `docker compose up -d frontend`. Rebuild after changes to frontend dependencies, `index.html`, Vite configuration, or Go code.

```sh
docker compose up -d --build --no-deps frontend
docker compose up -d --build --no-deps backend
docker compose logs -f frontend backend db
```

Use `docker compose exec db sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB"'` for local SQL. PostgreSQL initializes its user, password, and database on the first start with an empty volume. Later edits to `.env` leave the stored credentials and database in place.

Run `docker compose down` to stop and remove the containers. PostgreSQL data stays in the `db_data` named volume for the same Compose project.

## Database migrations

From the repository root, set up the local `.env` as described above and run the migration CLI through Docker Compose.

```sh
docker compose up -d --wait db
docker compose run --rm migrate up
docker compose run --rm migrate version
```

The initial applied version is `1`. Before the first migration, `version` reports `no migration`. The one-off `migrate` service uses `POSTGRES_DB`, `POSTGRES_USER` and `POSTGRES_PASSWORD` from the local environment or `.env`. It connects on the Compose network and tracks the version and dirty flag in `public.schema_migrations`. Migration execution is explicit and independent of backend startup.

The [v0.4 design](docs/database/README.md) is the schema reference. The versioned SQL lives in [backend/migrations](backend/migrations). The initial `up` file copies the approved SQL verbatim, including its transaction. Add a new version for future schema changes. If `version` reports a dirty state after an interrupted or failed migration, inspect the actual schema before retrying or changing migration metadata.

### Disposable migration test

```sh
sh backend/migration-tests/smoke-test.sh
```

The test uses the Compose PostgreSQL image, generates its own local credentials and starts a uniquely named Compose project with a fresh volume. It compares the migrated schema to the approved SQL, exercises constraints and triggers with synthetic data, and runs `up`, `down 1`, then `up` again on the same test database. The script removes its temporary containers and volume on exit. Run rollback through this test on disposable data, since reversing the initial migration drops the auction tables and their contents.
