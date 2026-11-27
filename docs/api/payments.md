# PayPal Sandbox payments

Midas Touch runs a first-party integration with a single platform Sandbox merchant account. Buyers approve simulated payments on PayPal-hosted pages. Seller notifications confirm the order was paid through the simulated platform merchant account. Seller onboarding, seller payouts, real money, card collection, refunds, disputes and shipping are outside this workflow.

## Sandbox configuration

Create or select a Merchant application in the PayPal Developer Dashboard. Get the sandbox business account's merchant ID and the application's sandbox client ID and secret. Create a separate sandbox personal account for approval. Keep those values in the ignored local `.env` or approved local secret configuration. [PayPal REST API requests](https://developer.paypal.com/api/make-api-requests/)

| Environment variable | Value |
| --- | --- |
| `PAYMENT_PROVIDER` | `paypal` |
| `PAYPAL_ENVIRONMENT` | `sandbox` |
| `PAYPAL_CLIENT_ID` | Sandbox application client ID |
| `PAYPAL_CLIENT_SECRET` | Sandbox application secret |
| `PAYPAL_MERCHANT_ID` | Sandbox business merchant ID |
| `APP_BASE_URL` | Exact browser origin. HTTPS outside local development. For loopback HTTP set `AUTH_ALLOW_INSECURE_COOKIE=1` and the existing `MAIL_ALLOW_INSECURE_LOCAL=1`. |

All three credential fields may be empty to disable payments. Partial credentials, live configuration, and invalid origins fail startup. Credentials are sent only server-side to the Sandbox OAuth endpoint. The client caches the bearer token until shortly before expiry, validates TLS certificates, uses three-second HTTP timeouts, bounds response bodies to 256 KiB, and refuses API redirects. The browser receives a validated `https://www.sandbox.paypal.com/checkoutnow` URL with the expected order token. The backend selects its fixed API destination and paths. Client responses and logs omit raw provider response bodies and authentication secrets.

## API contracts

Each mutation requires the winning buyer's session, verified email, same-origin CSRF checks, and exactly one `X-Expected-Account` header with the buyer ID currently displayed by the client. The server compares the header to the authenticated account, then verifies ownership. Send `Content-Type: application/json`. Paths use the local order ID.

| Endpoint | JSON request | Result |
| --- | --- | --- |
| `POST /api/orders/{id}/checkout` | `{}` | `200 {"status":"approval_required","approval_url":"https://www.sandbox.paypal.com/checkoutnow?token=..."}` for hosted approval. If PayPal already confirms approval, returns `200 {"status":"approval_required","approval_token":"..."}` to resume confirmation in the app. |
| `POST /api/orders/{id}/capture` | `{"token":"<PayPal order token>"}` | Verifies the token against the stored provider order. Captures only when the trusted provider state allows it. |
| `POST /api/orders/{id}/reconcile` | `{}` | Retrieves current provider state for a known attempt. |

Any mutation can return `200 {"status":"paid"}` for an already-paid order, or when a verified capture commits. A definitive unsuccessful attempt returns `200 {"status":"failed"}`. An incomplete, pending, or uncertain outcome returns `202 {"status":"processing"}`. Refresh the order to read committed local state. Wait a few seconds before retrying.

| HTTP status | Error codes |
| --- | --- |
| 400 | `invalid_request` for unsupported fields, content type, or token format |
| 401 | `authentication_required` |
| 403 | `permission_denied`, `email_verification_required`, `cross_origin_denied` |
| 404 | `not_found` for missing or other buyers' orders |
| 409 | `account_changed`, `payment_busy`, `payment_limit_exceeded`, `payment_token_mismatch`, `payment_review_required`, `payment_funding_declined`, `no_payment_attempt` |
| 429 | `payment_rate_limited` with `Retry-After` |
| 503 | `payments_disabled` |

The protected return page is `/buyer/orders/{id}/checkout`. PayPal appends its token to the return URL. The cancellation URL adds `cancelled=1`. Viewing or cancelling the return page has no payment side effect. The buyer confirms with a POST and can resume the same checkout after cancellation. The frontend renders a paid result from the private order API after server verification. [Private orders API](orders.md)

## State and recovery

`creating` → `approval_required` → `capture_uncertain` → `capture_pending`, `completed`, or `failed`. A verified void can move an approval-stage attempt to `failed` without a capture. A completed or failed attempt is historical. A new attempt requires trusted evidence that the old attempt is terminal and unsuccessful. A URL cancellation, timeout, an ordinary upstream error, an incomplete record, or a completed PayPal order by itself establishes no payment outcome.

1. Checkout commits the attempt with its merchant and stable create and capture UUIDs. It posts one `CAPTURE` purchase unit using the stored USD cents, exact decimal text, and reference `midas-order-{id}`. It persists the provider order ID before returning approval. A resumed attempt uses the stored provider order or the original create request ID.
2. Capture verifies session, order ownership and token, commits the capture intent, then fetches provider state. It can POST capture with the original request ID when the order is approved and has no capture. After an ambiguous response, it fetches the existing provider order and any required capture details.
3. Confirmation requires the expected provider order, one purchase unit with the stored reference, expected gross amount and USD, expected merchant, and exactly one complete, final capture with a valid ID. Order details and, when needed, Payments v2 capture details fill fields omitted from the initial response. Unknown, mismatched, partial, or multiple captures remain unresolved.
4. A short PostgreSQL transaction marks the payment completed, the order paid and the listing sold, then writes the auction audit event and the buyer and eligible seller notifications. A retry observes the committed state without creating duplicate events. The auction result stays immutable. [PayPal Orders v2](https://developer.paypal.com/api/orders/v2/) · [PayPal Payments v2](https://developer.paypal.com/api/payments/v2/)

PayPal's default documented idempotency window is six hours. This integration permits a repeat POST with the original key for up to five hours and 50 minutes from persisting the initial POST window. The capture window starts only after a trusted lookup confirms that the order can be captured. After that, known provider orders can still be queried. When creation is ambiguous after the deadline and no provider order ID is stored, checkout fails closed. An operator needs to investigate the sandbox merchant account using the local attempt's request ID, reference and timestamps. Preserve the financial history and verify provider state before any reviewed repair. If PayPal declines a funding source but the order remains nonterminal, the hosted flow keeps the attempt unresolved and reports the decline. It requires authoritative terminal evidence before offering a new checkout. A merchant configuration change also requires review of earlier unresolved attempts. [PayPal idempotency](https://developer.paypal.com/api/rest/reference/idempotency/) · [PayPal Orders capture SDK reference](https://developer.paypal.com/serversdk/php/api-endpoints/orders/capture-order)

## Concurrency and lifecycle

PostgreSQL transactions cannot atomically commit PayPal's independent network operation. After the intent commits, a per-order PostgreSQL session advisory lock serializes payment operations, including reconciliation across app instances connected to the same database. The lock uses one pooled connection while external calls run. Short local writes acquire authorization records when needed, then listing, order and payment rows. Payment processing releases transaction and row locks before each provider call. A pool-aware semaphore bounds concurrent operations per backend. The API limits each account to 24 mutation requests per minute and applies a persisted two-second attempt cooldown.

The reconciliation worker wakes at startup and then every five seconds. Each sweep selects up to eight due capture attempts for the configured merchant and uses bounded per-attempt contexts. Unresolved attempts back off up to five minutes. The worker only GETs provider state and never initiates a charge. It uses the same advisory lock as HTTP requests. Graceful shutdown cancels and joins the worker before closing the PostgreSQL pool. Local development needs no webhooks. A later publicly reachable integration can add verified PayPal webhooks and reuse the same authoritative reconciliation and transaction.

## Verification

Run the ordinary Go suite without PayPal credentials. The integration suite uses deterministic test doubles and PostgreSQL 18.7. From `backend/`, set the usual `PG*` variables to an isolated PostgreSQL test database and run

```sh
AUTH_TEST_POSTGRES=1 MARKETPLACE_TEST_POSTGRES=1 AUCTIONS_TEST_POSTGRES=1 go test -count=1 ./...
AUTH_TEST_POSTGRES=1 MARKETPLACE_TEST_POSTGRES=1 AUCTIONS_TEST_POSTGRES=1 go test -race -count=1 ./...
go vet ./...
go build ./...
```

For an opt-in real Sandbox run, use a fresh Compose project and volume, apply migration 4, seed categories, enable sandbox credentials, and start the mail and app services. Open the exact configured origin.

1. Register one seller and two buyers using fictional emails. Verify buyers through Mailpit. Publish an English auction within the cap. Place competing bids from distinct buyer sessions.
2. Wait for expiry or prepare an isolated deadline fixture. To shorten the demonstration, stop the backend before making fixture changes. On the disposable database only, use the controlled SQL below before placing bids. Then restart the backend and complete both bids before the resulting deadline.
3. Verify that the winner sees an awaiting-payment order at the final price. The losing buyer should see no order and receive 404 when requesting its ID or attempting checkout.
4. As the winner, open PayPal Sandbox checkout and approve with the sandbox personal buyer. Confirm in the app. Verify the order is paid there and the listing is sold in PostgreSQL. The seller sees the paid order. Both buyer and eligible seller see one new payment notification.
5. Refresh the return page and repeat confirmation or reconciliation. Check the same local order, one completed payment and capture ID, and one event plus one notification per recipient. Restart the backend and verify that the buyer Payments view and seller Orders view retain the purchase.

To stage an earlier deadline for one synthetic published auction, use `psql` with the synthetic auction ID in the `auction_id` variable. The fixture shifts both timestamps consistently with the stored duration. The production service continues using its normal time and publication rules.

```sql
BEGIN;
ALTER TABLE auctions DISABLE TRIGGER auctions_update_guard_trg;
WITH fixture AS (SELECT clock_timestamp() + interval '3 minutes' AS deadline)
UPDATE auctions a SET ends_at = fixture.deadline,
    starts_at = fixture.deadline - make_interval(secs => a.duration_seconds)
FROM fixture
WHERE a.id = :'auction_id'::bigint AND a.status = 'active'
    AND NOT EXISTS (SELECT 1 FROM bids WHERE auction_id = a.id);
ALTER TABLE auctions ENABLE TRIGGER auctions_update_guard_trg;
COMMIT;
```

Orders above the product cap, provider records unavailable after expiration, and records that fail verification require manual review. Unpaid listings remain reserved. [PayPal Orders integration walkthrough](https://developer.paypal.com/whats-an-order/)
