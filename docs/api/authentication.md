# Authentication API

The React application calls relative `/api/auth/…` URLs. The browser sends and stores the session cookie. All authentication responses carry `Cache-Control: no-store`. Registration and login require `Content-Type: application/json` and a single JSON object of at most 16 KiB. Logout takes no body.

## Endpoints

| Method and path | Request | Success |
| --- | --- | --- |
| `POST /api/auth/register` | Registration JSON | `201`, user JSON, session cookie |
| `POST /api/auth/login` | Email and password JSON | `200`, user JSON, fresh session cookie |
| `GET /api/auth/me` | Session cookie | `200`, user JSON |
| `POST /api/auth/logout` | Session cookie if present | `204`, empty body, expired session cookie |

Buyer registration example

```json
{
  "email": "buyer@example.test",
  "password": "correct horse battery staple",
  "first_name": "Dana",
  "last_name": "Lee",
  "account_type": "buyer",
  "phone": "+7 700 000 0000",
  "nickname": "Tabletop Fan"
}
```

Seller registration example

```json
{
  "email": "seller@example.test",
  "password": "a long seller passphrase",
  "first_name": "Sam",
  "last_name": "Lee",
  "account_type": "seller",
  "storefront_name": "Dice House"
}
```

Public registration accepts `buyer` and `seller` accounts. Supply first and last names of 1–100 characters. Phone is optional and accepts up to 40 characters without requiring a regional format. Buyer nicknames are optional and must have 2–40 characters when present. Seller storefront names are required and must have 2–120 characters. The API trims display fields and treats blank optional values as absent. The client supplies the storefront name and the server assigns an active owner membership. Unknown fields are rejected. New accounts start with `email_verified: false`.

Email must be an ASCII mailbox of at most 320 bytes. Registration and login both trim and lowercase the address. PostgreSQL enforces case-insensitive email and nickname uniqueness, including when concurrent requests race. Passwords support 15–256 Unicode code points at registration, including spaces at either end, with no character-class requirements. They are preserved as entered.

Login example

```json
{
  "email": "buyer@example.test",
  "password": "correct horse battery staple"
}
```

Registration, login, and current-user lookup all return the user object directly. Account and storefront IDs are decimal strings to preserve PostgreSQL `BIGINT` precision in JavaScript.

```json
{
  "id": "12",
  "email": "buyer@example.test",
  "first_name": "Dana",
  "last_name": "Lee",
  "account_type": "buyer",
  "email_verified": false,
  "buyer": { "nickname": "Tabletop Fan" }
}
```

```json
{
  "id": "13",
  "email": "seller@example.test",
  "first_name": "Sam",
  "last_name": "Lee",
  "account_type": "seller",
  "email_verified": false,
  "seller": {
    "storefront_id": "4",
    "storefront_name": "Dice House",
    "role": "owner",
    "membership_active": true,
    "storefront_active": true
  }
}
```

A buyer with no nickname returns `"nickname": null`. A pre-provisioned admin whose credentials use the supported hash format has neither profile object. Public registration cannot create admins.

### Errors

```json
{
  "error": {
    "code": "invalid_credentials",
    "message": "Invalid email or password."
  }
}
```

| Status | Code | Meaning |
| --- | --- | --- |
| `400` | `invalid_request` | Invalid content type, JSON, or field values |
| `401` | `invalid_credentials` | Credentials failed, including unknown email or a suspended account |
| `401` | `authentication_required` | The session or active account cannot be authenticated |
| `403` | `cross_origin_denied` | A cross-origin state-changing request was rejected |
| `403` | `permission_denied` | The authenticated user lacks the required permission |
| `409` | `email_in_use`, `nickname_in_use` | Registration violates a uniqueness constraint |
| `429` | `rate_limited` | An attempt limit or the Argon2id concurrency limit was reached |
| `500` | `internal_error` | An unexpected server or database error occurred |
| `503` | `auth_unavailable` | The authentication database is temporarily unreachable or timed out |

The frontend treats an `/me` authentication-required response as a guest. An unavailable API displays a retry state. Auth requests give database work up to five seconds before returning an availability error. If logout reports a dependency error, the browser keeps the cookie so the user can retry revocation.

## Sessions and authorization

Registration creates the account, required profile, optional storefront, and first session in one transaction. Login verifies the password, rechecks the current account and profile, and issues a fresh session. In both flows, the same transaction invalidates the prior token presented by that browser, if any. The API issues the cookie after commit. Cookies from other devices continue to work. The React app allows one session-changing operation at a time in each tab. If requests from separate tabs overlap, the browser applies the cookies in response order. An unused issued session expires after 24 hours.

The cookie token encodes 32 bytes of cryptographic randomness using unpadded base64url. PostgreSQL holds its 32-byte SHA-256 digest and a 24-hour expiration. The expiration is fixed at issuance. Each authenticated request checks the database clock, user status, and required profile. Logging out deletes the matching row and expires the cookie. Repeated logout succeeds. Replaying a deleted or expired token receives `401`. A process-owned cleanup loop removes at most 500 expired rows at startup and once a minute using the expiration index and `SKIP LOCKED`. Expiration is enforced even when a row awaits cleanup.

Passwords are independently salted and hashed with Argon2id at 19 MiB, two iterations, and parallelism of one. Login does equivalent Argon2id work for an unknown email and rejects malformed stored hashes safely. PostgreSQL stores the encoded hash with its parameters. [OWASP Password Storage Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html)

Go handlers can wrap a route in `Service.Authenticate` and read the typed user via `UserFromContext`. `RequireAccountType` and `RequireVerifiedEmail` enforce separate permissions. A seller can see their account details with an inactive membership or storefront. Future seller operations must use `CanAccessStorefront` with the relevant storefront ID and allowed roles. Resource ownership and any write-time permission requirements belong in the operation itself. Email verification is pending for new accounts. A future verified-buyer bidding route must enforce it on the server.

## Cookies and cross-origin requests

`auction_session` is host-only with `Path=/`, `HttpOnly`, `SameSite=Lax`, and expiration matching the database. `Secure` is the default when `AUTH_ALLOW_INSECURE_COOKIE` is unset or `0`. Set `AUTH_ALLOW_INSECURE_COOKIE=1` explicitly for local HTTP development only. Compose passes this setting through and the example environment file opts into local HTTP.

Go wraps the API in `http.CrossOriginProtection`. It uses browser Fetch Metadata and falls back to comparing `Origin` and `Host` when Fetch Metadata is absent. The Vite proxy preserves the browser-facing `Host`. A same-origin production HTTPS proxy should preserve that host too. Registration, login, logout, and future unsafe methods go through the guard. Requests without Fetch Metadata or Origin can still be made by command-line clients. The application configures no CORS allowances or trusted origins. [Go net/http CrossOriginProtection](https://pkg.go.dev/net/http#CrossOriginProtection)

## Rate limits

Each ten-minute per-key window allows 60 login and 30 registration attempts per connection source, and 10 login and 5 registration attempts per normalized email. The source meter also counts malformed requests, and the email meter counts requests that pass field validation. Successful attempts count too. The app processes at most two password hashes concurrently and returns `429` if those slots are occupied.

The limiter holds up to 8,192 keys per Go process and releases expired entries during periodic sweeps on incoming attempts. It resets on process restart and does not coordinate across replicas. Go uses the peer IP from `RemoteAddr` and ignores forwarding headers. With the local topology `browser → Vite → Go → PostgreSQL`, browser clients share Vite's source quota. The same applies to another reverse proxy with no trusted IP integration. The normalized-email limit also applies across peers, so someone can temporarily consume another address's quota. A window expires without requiring users to take action.

## Local development and tests

For the browser flow, configure the local `.env` as shown in the root README, including `AUTH_ALLOW_INSECURE_COOKIE=1`. Apply `docker compose run --rm migrate up`, then run `docker compose up -d --build --wait` and open http://localhost:5173. The standalone `npm run dev` workflow still serves the catalogue and landing page, and real authentication needs the Go and PostgreSQL stack.

Register a buyer, confirm **Account** and **Log out** appear, and refresh `/account`. Log out and check that `/account` redirects to login while `/auctions` stays available. Log in again. In a different browser profile, register a seller and confirm its storefront and owner role. Try a duplicate registration and invalid credentials.

Run Go unit tests, race checks, vet, and build from `backend/`.

```sh
go test ./...
go test -race ./...
go vet ./...
go build ./...
```

For PostgreSQL integration tests, connect to a disposable database with `PGHOST`, `PGPORT`, `PGDATABASE`, `PGUSER`, `PGPASSWORD`, and `PGSSLMODE` set as appropriate. Run `AUTH_TEST_POSTGRES=1 go test -race -count=1 ./...` from `backend/`. Each test applies the SQL migrations in its own temporary schema and drops that schema afterward. The integration environment needs permission to create schemas. Run `sh backend/migration-tests/smoke-test.sh` from the repository root for independent migration rollback coverage. It creates its own Compose project and volume.
