# Auction Project

## Local development

Run these commands from the repository root with Docker Engine and the Docker Compose plugin. On Windows, enable Docker Desktop integration for Ubuntu and run Compose from WSL2. Keep the checkout on the WSL filesystem and use a WSL-side editor for file watching.

```sh
cp -n .env.example .env
```

Set `POSTGRES_PASSWORD` in the ignored `.env` to a password used only for local development, then start the stack.

```sh
docker compose config --quiet
docker compose up -d --build --wait
curl -fsS http://localhost:5173/api/health
```

Open http://localhost:5173. Vite serves the existing frontend and forwards `/api` to Go. The health request returns `{"status":"ok"}`. PostgreSQL and Go listen on the Compose network.

Edits under `front-end/src/` and `front-end/public/` reach Vite through read-only bind mounts. If the editor fails to trigger updates, set `DEV_WATCH_POLLING=1` in `.env` and run `docker compose up -d frontend`. Rebuild after changes to frontend dependencies, `index.html`, Vite configuration, or Go code.

```sh
docker compose up -d --build --no-deps frontend
docker compose up -d --build --no-deps backend
docker compose logs -f frontend backend db
```

Use `docker compose exec db sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB"'` for local SQL. PostgreSQL initializes its user, password, and database on the first start with an empty volume. Later edits to `.env` leave the stored credentials and database in place.

Run `docker compose down` to stop and remove the containers. PostgreSQL data stays in the `db_data` named volume for the same Compose project.
