# Midas Touch

## Local development

### Frontend only

Start from the repository root with Node.js 22.12 or newer and npm.

```sh
cd front-end
npm ci
npm run dev
```

Open the URL printed by Vite, usually http://localhost:5173. The lockfile includes `react-router-dom`, so `npm ci` installs it with the other dependencies. Live marketplace data and seller actions require the Go API and PostgreSQL. Use the full-stack setup below, or start Vite with `API_PROXY_TARGET=http://localhost:8080 npm run dev` against a standalone backend.

### Full stack with Docker Compose

Run these commands from the repository root with Docker Engine and the Docker Compose plugin. On Windows, enable Docker Desktop integration for Ubuntu and run Compose from WSL2. Keep the checkout on the WSL filesystem and use a WSL-side editor for file watching.

```sh
cp -n .env.example .env
```

Set `POSTGRES_PASSWORD` in the ignored `.env` to a password used only for local development. Set `AUTH_ALLOW_INSECURE_COOKIE=1` in your local `.env` for browser authentication over HTTP. Use the default secure cookie setting for HTTPS. Apply the [database migrations](#database-migrations) before starting the updated stack. For Mailpit, add the mail settings from `.env.example` to an existing local `.env`.

```sh
docker compose --profile dev-mail config --quiet
docker compose --profile dev-mail up -d --build --wait
curl -fsS http://localhost:5173/api/health
curl -fsS http://localhost:5173/api/ready
```

Open http://localhost:5173. The frontend container runs `npm run dev`, and Vite forwards `/api` requests and WebSocket upgrades to Go. See the [authentication API](docs/api/authentication.md) for registration, login, and session testing. `GET /api/health` reports liveness with HTTP 200 and `{"status":"ok"}`. `GET /api/ready` checks PostgreSQL and returns HTTP 200 with `{"status":"ready"}` or HTTP 503 with `{"status":"not_ready"}`.

Compose waits for PostgreSQL's health check before starting Go. The backend uses `PGHOST=db`, `PGPORT=5432`, and `PGSSLMODE=disable` on the local Compose network. Compose sets `PGDATABASE`, `PGUSER`, and `PGPASSWORD` from `POSTGRES_DB`, `POSTGRES_USER`, and `POSTGRES_PASSWORD`. The backend verifies its own connection before serving HTTP and exits with a startup error if verification fails.

Edits under `front-end/src/` and `front-end/public/` reach Vite through read-only bind mounts. If the editor fails to trigger updates, set `DEV_WATCH_POLLING=1` in `.env` and run `docker compose up -d frontend`. Rebuild after changes to frontend dependencies, `index.html`, Vite configuration, or Go code.

```sh
docker compose up -d --build --no-deps frontend
docker compose up -d --build --no-deps backend
docker compose logs -f frontend backend db
```

Use `docker compose exec db sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB"'` for local SQL. PostgreSQL initializes its user, password, and database on the first start with an empty volume. Later edits to `.env` leave the stored credentials and database in place.

Run `docker compose --profile dev-mail down` to stop and remove the containers. PostgreSQL data and listing photos persist in the `db_data` and `listing_images` named volumes for the same Compose project.

### Verify an email with Mailpit

The `dev-mail` profile starts Mailpit alongside the app. Register with a fictional address, then open http://localhost:8025 and find **Verify your Midas Touch email**. Open the link and select **Confirm email**. Your account page shows **Verified** after the next session check.

Mailpit’s inbox binds to `127.0.0.1:8025`. SMTP is available only on the Compose network at `mailpit:1025`. The development settings opt into plaintext SMTP and loopback application links. The app can still start and serve requests if Mailpit is stopped. Registration reports whether SMTP accepted the message, and an unverified user can request a replacement from **Account**.

To switch to an SMTP provider, set `SMTP_HOST`, `MAIL_FROM`, and the provider’s port and credentials. Choose `SMTP_TLS_MODE=starttls` or `implicit`, use an HTTPS `APP_BASE_URL`, and turn off `MAIL_ALLOW_INSECURE_LOCAL` and `AUTH_ALLOW_INSECURE_COOKIE`. Start the application without the `dev-mail` profile. [SMTP configuration and failure behavior](docs/api/authentication.md#smtp-and-mailpit)

### Seller listings and auctions

After applying the database migrations, initialize the catalogue categories.

```sh
docker compose run --rm --build backend /usr/local/bin/auction-backend seed-categories
```

The seed is safe to repeat and preserves category IDs. Register or log in as a seller, open **Account**, then select **My listings** to manage listings and photos. Storefront owners can update their public profile under **Storefront settings**. Use **My auctions** to configure, preview and publish English auctions. The public catalogue reads live data from PostgreSQL. An empty database shows no live auctions.

Compose stores photos in the `listing_images` named volume at the path set by `LISTING_IMAGE_STORAGE_DIR`. See the [marketplace API](docs/api/marketplace.md) for listing permissions and photo storage. The [auctions API](docs/api/auctions.md) covers publication, cancellation, catalogue filters, image history and the temporary expiry behavior.

The public auction-detail page subscribes to auction changes over WebSocket and reconciles through REST. Use the browser origin configured as `APP_BASE_URL` when opening the frontend. Without an override, the standard loopback Vite origins on port 5173 are accepted. [Real-time protocol, proxy setup and single-instance architecture](docs/api/realtime.md)

Buyer and seller dashboards include a private notifications inbox for outbids and auction results. The inbox persists in PostgreSQL and the authenticated navigation refreshes the unread count through REST. [Notifications API and delivery guarantees](docs/api/notifications.md)

### Orders and Sandbox checkout

Auction winners can open **Buyer → Orders** to pay through PayPal Sandbox and **Payments** to review past attempts. **Seller → Orders** shows awaiting-payment and paid purchases within the existing owner and employee scope. Configure sandbox credentials in the ignored local `.env` to enable checkout. The platform merchant receives simulated funds. [Orders API](docs/api/orders.md) · [PayPal Sandbox setup and verification](docs/api/payments.md)

## Database migrations

From the repository root, set up the local `.env` as described above and run the migration CLI through Docker Compose. Stop any running backend before moving from migration 3 to 4. Restart it with the updated code after migration so new auction winners receive orders.

```sh
docker compose stop backend
```

```sh
docker compose up -d --wait db
docker compose run --rm migrate up
docker compose run --rm migrate version
```

The current migration version is `4`. Before the first migration, `version` reports `no migration`. The one-off `migrate` service uses `POSTGRES_DB`, `POSTGRES_USER` and `POSTGRES_PASSWORD` from the local environment or `.env`. It connects on the Compose network and tracks the version and dirty flag in `public.schema_migrations`. Migration execution is explicit and independent of backend startup.

The [v0.7 schema reference](docs/database/README.md) covers immutable winning orders and Sandbox payment attempts. The versioned SQL lives in [backend/migrations](backend/migrations). The initial `up` file copies the approved SQL verbatim, including its transaction. Add a new version for future schema changes. If `version` reports a dirty state after an interrupted or failed migration, inspect the actual schema before retrying or changing migration metadata.

### Disposable migration test

```sh
sh backend/migration-tests/smoke-test.sh
```

The test uses the Compose PostgreSQL image, generates its own local credentials and starts a uniquely named Compose project with a fresh volume. It compares all four migrated schemas to the SQL reference and exercises constraints and triggers with synthetic data. It checks that reversing migration 3 keeps existing accounts, sessions, listings, auctions, and bids. It tests order backfill, rejects inconsistent legacy data, and confirms that migration 4 refuses rollback with payment history. It also reverses migrations 2 and 1 and reapplies all four. The script removes its temporary containers and volume on exit. Run rollback through this test on disposable data, since reversing the initial migration drops the auction tables and their contents.
