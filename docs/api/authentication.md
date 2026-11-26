# Authentication API

The React application calls relative `/api/auth/…` URLs. The browser sends and stores the session cookie. All authentication responses carry `Cache-Control: no-store`. Registration, login, and verification require `Content-Type: application/json` and a single JSON object of at most 16 KiB. Logout and resend take no body.

## Endpoints

| Method and path | Request | Success |
| --- | --- | --- |
| `POST /api/auth/register` | Registration JSON | `201`, user JSON with delivery status, session cookie |
| `POST /api/auth/login` | Email and password JSON | `200`, user JSON, fresh session cookie |
| `GET /api/auth/me` | Session cookie | `200`, user JSON |
| `POST /api/auth/logout` | Session cookie if present | `204`, empty body, expired session cookie |
| `POST /api/auth/verify-email` | `{"token":"<verification-token>"}` | `200`, `{"email_verified":true}` |
| `POST /api/auth/resend-verification` | Session cookie | `200`, `{"verification_email_delivery":"sent","verification_retry_after_seconds":60}` |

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

Registration also returns `verification_email_delivery` as `"sent"` or `"failed"` and `verification_retry_after_seconds` as `60`. These fields are additive and apply only to the registration response. Delivery status describes SMTP acceptance, while `email_verified` describes the account. A delivery failure still returns `201` and the session cookie.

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
| `400` | `invalid_verification_token` | Token has the wrong format, is expired, replaced or consumed, or is invalid for the current account |
| `401` | `invalid_credentials` | Credentials failed, including unknown email or a suspended account |
| `401` | `authentication_required` | The session or active account cannot be authenticated |
| `403` | `cross_origin_denied` | A cross-origin state-changing request was rejected |
| `403` | `permission_denied` | The authenticated user lacks the required permission |
| `409` | `email_in_use`, `nickname_in_use` | Registration violates a uniqueness constraint |
| `409` | `email_already_verified` | Resend was requested for an already verified account |
| `429` | `rate_limited` | An attempt limit, resend cooldown, or Argon2id concurrency limit was reached |
| `500` | `internal_error` | An unexpected server or database error occurred |
| `503` | `auth_unavailable` | The authentication database is temporarily unreachable or timed out |
| `503` | `verification_delivery_failed` | A replacement token was stored and SMTP delivery failed |

The frontend treats an `/me` authentication-required response as a guest. An unavailable API displays a retry state. Auth requests give database work up to five seconds before returning an availability error. If logout reports a dependency error, the browser keeps the cookie so the user can retry revocation.

## Sessions and authorization

Registration creates the account, required profile, optional storefront, first session, and verification token in one transaction. Login verifies the password, rechecks the current account and profile, and issues a fresh session. In both flows, the same transaction invalidates the prior token presented by that browser, if any. The API issues the cookie after commit. Cookies from other devices continue to work. The React app allows one session-changing operation at a time in each tab. If requests from separate tabs overlap, the browser applies the cookies in response order. An unused issued session expires after 24 hours.

The cookie token encodes 32 bytes of cryptographic randomness using unpadded base64url. PostgreSQL holds its 32-byte SHA-256 digest and a 24-hour expiration. The expiration is fixed at issuance. Each authenticated request checks the database clock, user status, and required profile. Logging out deletes the matching row and expires the cookie. Repeated logout succeeds. Replaying a deleted or expired token receives `401`. A process-owned cleanup loop removes at most 500 expired rows at startup and once a minute using the expiration index and `SKIP LOCKED`. Expiration is enforced even when a row awaits cleanup.

Passwords are independently salted and hashed with Argon2id at 19 MiB, two iterations, and parallelism of one. Login does equivalent Argon2id work for an unknown email and rejects malformed stored hashes safely. PostgreSQL stores the encoded hash with its parameters. [OWASP Password Storage Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html)

Go handlers can wrap a route in `Service.Authenticate` and read the typed user via `UserFromContext`. `RequireAccountType` and `RequireVerifiedEmail` enforce separate permissions. A seller can see their account details with an inactive membership or storefront. Future seller operations must use `CanAccessStorefront` with the relevant storefront ID and allowed roles. Resource ownership and any write-time permission requirements belong in the operation itself. New accounts start unverified and can log in, log out, and browse. A future verified-buyer bidding route must enforce verified-buyer authorization on the server.

## Email verification lifecycle

**Issuance.** Registering a buyer or seller persists the token digest alongside the account and initial session. After commit, the handler attempts SMTP once, with a three-second budget within the existing auth request deadline. SMTP acceptance means the relay accepted the message for delivery. A failed delivery leaves the account and session usable and keeps the user unverified.

**Confirmation.** The link is built from `APP_BASE_URL` and uses `/verify-email#token=…`. Browsers leave the fragment out of the HTTP request. Opening the page displays a button, allowing mail scanners to follow the link without verifying the address. Clicking **Confirm email** sends the token in a JSON POST body. Confirmation works from a guest browser and never issues a session cookie. The frontend removes the fragment after success or definitive rejection and rechecks `/me` after success. The account UI always reflects the current browser session, even when it opened a link for another account.

**Storage and locking.** Go generates 32 independent random bytes and encodes them with unpadded base64url. PostgreSQL stores the SHA-256 digest of the random bytes, the issued email, and timestamps for a 24-hour lifetime. Confirmation looks up the token owner, locks the user row, then rechecks the token digest, current email, account status, and expiry. One transaction consumes the token and sets `email_verified_at` and `updated_at`. The existing cleanup worker removes up to 500 expired verification tokens at startup and each minute. The database expiry check applies even before cleanup.

**Resend.** An authenticated active account can request a replacement for its current email. Resend locks the same user row, checks verification status and the issuance interval, and replaces the previous digest before SMTP. The previous link becomes invalid even if the replacement email fails to send. The account page displays a cooldown and uses the `Retry-After` header on `429` or delivery-related `503`. Accounts from v0.5 can request a verification email through this endpoint.

## SMTP and Mailpit

| Setting | Local Compose example | Encrypted SMTP |
| --- | --- | --- |
| `SMTP_HOST` | `mailpit` | Provider’s certificate hostname |
| `SMTP_PORT` | `1025` | Provider port, default `587` for STARTTLS or `465` for implicit TLS |
| `SMTP_USERNAME`, `SMTP_PASSWORD` | Empty | Set both when the provider requires authentication |
| `SMTP_TLS_MODE` | `none` | `starttls` by default, or `implicit` |
| `MAIL_FROM` | `no-reply@auction.test` | Plain sender address approved by the provider |
| `APP_BASE_URL` | `http://localhost:5173` | Public HTTPS origin, optional port, no subpath, query, or fragment |
| `MAIL_ALLOW_INSECURE_LOCAL` | `1` | Unset or `0` |

The mailer uses Go’s `net/smtp` protocol client with a context-aware dialer, TLS 1.2 or higher, verified certificates and hostnames, and a connection deadline covering all SMTP commands. For STARTTLS it requires the upgrade before sending credentials or message data. The plaintext setting accepts only `mailpit:1025` without credentials and requires the local opt-in. The same opt-in allows HTTP application links for loopback origins. SMTP configuration is validated at startup. Network connections are opened only when sending. With SMTP entirely unconfigured, the app can run and reports failed delivery until SMTP is configured. [Go SMTP package](https://pkg.go.dev/net/smtp)

Start local Mailpit with `docker compose --profile dev-mail up -d --build --wait` and open http://localhost:8025. The inbox is published to loopback, and SMTP is internal to Compose. The pinned Mailpit service captures messages locally. To use a real provider, set the encrypted values above and omit the development profile. Keep production credentials in the environment or secret store. [Official Mailpit image documentation](https://mailpit.axllent.org/docs/install/docker/)

## Cookies and cross-origin requests

`auction_session` is host-only with `Path=/`, `HttpOnly`, `SameSite=Lax`, and expiration matching the database. `Secure` is the default when `AUTH_ALLOW_INSECURE_COOKIE` is unset or `0`. Set `AUTH_ALLOW_INSECURE_COOKIE=1` explicitly for local HTTP development only. Compose passes this setting through and the example environment file opts into local HTTP.

Go wraps the API in `http.CrossOriginProtection`. It uses browser Fetch Metadata and falls back to comparing `Origin` and `Host` when Fetch Metadata is absent. The Vite proxy preserves the browser-facing `Host`. A same-origin production HTTPS proxy should preserve that host too. Registration, login, logout, verification, resend, and future unsafe methods go through the guard. Requests without Fetch Metadata or Origin can still be made by command-line clients. The application configures no CORS allowances or trusted origins. [Go net/http CrossOriginProtection](https://pkg.go.dev/net/http#CrossOriginProtection)

## Rate limits

Each ten-minute per-key window allows 60 login and 30 registration attempts per connection source, and 10 login and 5 registration attempts per normalized email. The source meter also counts malformed requests, and the email meter counts requests that pass field validation. Successful attempts count too. The app processes at most two password hashes concurrently and returns `429` if those slots are occupied.

The limiter holds up to 8,192 keys per Go process and releases expired entries during periodic sweeps on incoming attempts. It resets on process restart and does not coordinate across replicas. Go uses the peer IP from `RemoteAddr` and ignores forwarding headers. With the local topology `browser → Vite → Go → PostgreSQL`, browser clients share Vite's source quota. The same applies to another reverse proxy with no trusted IP integration. The normalized-email limit also applies across peers, so someone can temporarily consume another address's quota. A window expires without requiring users to take action.

Verification accepts up to 60 attempts per source per ten minutes using the normal auth limiter. Resend enforces at least 60 seconds between issuances in PostgreSQL and at most five resend attempts per rolling hour per account in process memory. Attempts that reach issuance count even if SMTP fails. The hourly limiter holds at most 8,192 accounts, expires old entries, and resets on process restart. The database cooldown survives a restart.

## Local development and tests

For the browser flow, configure the local `.env` as shown in the root README, including `AUTH_ALLOW_INSECURE_COOKIE=1`. Apply `docker compose run --rm migrate up`, then run `docker compose --profile dev-mail up -d --build --wait` and open http://localhost:5173. The standalone `npm run dev` workflow still serves the catalogue and landing page, and real authentication needs the Go and PostgreSQL stack.

Register a buyer, confirm **Account** and **Log out** appear, and refresh `/account`. Log out and check that `/account` redirects to login while `/auctions` stays available. Log in again. In a different browser profile, register a seller and confirm its storefront and owner role. Try a duplicate registration and invalid credentials. In the Mailpit inbox, open a delivered link and check that the account is still pending before selecting **Confirm email**. Reload the account and confirm that it is verified. Try the same link again and confirm that it is rejected.

Run Go unit tests, race checks, vet, and build from `backend/`.

```sh
go test ./...
go test -race ./...
go vet ./...
go build ./...
```

For PostgreSQL integration tests, connect to a disposable database with `PGHOST`, `PGPORT`, `PGDATABASE`, `PGUSER`, `PGPASSWORD`, and `PGSSLMODE` set as appropriate. Run `AUTH_TEST_POSTGRES=1 go test -race -count=1 ./...` from `backend/`. Each test applies all three SQL migrations in its own temporary schema and drops that schema afterward. Go’s SMTP tests use loopback listeners and synthetic TLS certificates. The opt-in `TestMailpitVerificationFlow` sends a real SMTP message through the disposable Compose `mailpit` service and retrieves its link through the read API. Run it from a Go container on that project’s network with the disposable `PG*` settings, `AUTH_TEST_POSTGRES=1`, and `AUTH_TEST_MAILPIT_URL=http://mailpit:8025`. The integration environment needs permission to create schemas. Run `sh backend/migration-tests/smoke-test.sh` from the repository root for independent migration rollback coverage. It creates its own Compose project and volume.
