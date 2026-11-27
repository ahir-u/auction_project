# Auctions API

The same-origin API uses the existing [authentication session](authentication.md) and origin protection for authenticated routes. IDs in paths and JSON are canonical positive decimal strings. Monetary fields are integer USD cents. Timestamps use RFC 3339 and come from PostgreSQL. Responses carry `Cache-Control: no-store`. Public auction-detail clients can subscribe to invalidations and reconcile through these REST routes. [WebSocket protocol](realtime.md)

## Seller routes

| Method and path | Success | Behavior |
| --- | --- | --- |
| `GET /api/seller/auctions` | `200` | Array of the seller's drafts, active auctions and history. Ordered by creation time, then ID, both descending. |
| `GET /api/seller/auctions/{id}` | `200` | One seller auction. |
| `POST /api/auctions` | `201` | Creates a draft and sets `Location: /api/seller/auctions/{id}`. |
| `PATCH /api/auctions/{id}` | `200` | Updates the supplied terms of a draft. |
| `POST /api/auctions/{id}/publish` | `200` | Publishes a draft and starts its countdown immediately. Send the current revision as JSON. |
| `POST /api/auctions/{id}/cancel` | `200` | Discards a draft or cancels an eligible active auction. Send an empty body. |

Owners can manage auctions for every listing in their storefront. Employees can manage auctions for listings they created in their current storefront. The account, membership and storefront must be active. The existing marketplace email verification policy allows an active unverified seller to use these routes. All writes recheck the authorization records and listing scope in the transaction.

Create requests require every field shown below. PATCH accepts a nonempty subset of `format`, `starting_price_cents`, `minimum_increment_cents` and `duration_seconds`. The associated listing is fixed when the draft is created. JSON writes require one object with `Content-Type: application/json` and a 64 KiB body limit. Unknown fields and null terms are invalid.

```json
{
  "listing_id": "42",
  "format": "english",
  "starting_price_cents": 2500,
  "minimum_increment_cents": 250,
  "duration_seconds": 86400
}
```

Only `english` is supported. `dutch`, `sealed_first_price`, `vickrey` and other format values return `unsupported_format`. Starting price and minimum increment each range from 1 through 100,000,000 cents. The bid amount range is independent of this term configuration cap. Duration is an integer between 3,600 and 2,592,000 seconds inclusive. The seller workspace offers 24-hour, 3-day and 7-day presets. USD is assigned by the server.

Publication requires `{"expected_revision":"2026-11-26T10:00:00.123456Z"}`. Send the exact `updated_at` string from the draft GET, create or PATCH response. Keep its full precision through the browser. Under the auction lock the server compares it with the persisted revision. On `409 stale_draft_revision`, refresh the draft and ask the seller to review and confirm the latest terms. Show the published terms from the successful response.

All single seller responses use this representation. `listing_title` comes from the snapshot once published. `can_publish` and `can_cancel` describe eligibility at the time of the read. Writes reevaluate eligibility under lock.

```json
{
  "id": "73",
  "listing_id": "42",
  "listing_title": "Ivory dice set",
  "format": "english",
  "status": "draft",
  "effective_status": "draft",
  "currency_code": "USD",
  "starting_price_cents": 2500,
  "minimum_increment_cents": 250,
  "duration_seconds": 86400,
  "starts_at": null,
  "ends_at": null,
  "closed_at": null,
  "cancellation_reason": null,
  "created_at": "2026-11-26T10:00:00Z",
  "updated_at": "2026-11-26T10:00:00Z",
  "can_publish": true,
  "can_cancel": true,
  "highest_bid_cents": null,
  "bid_count": 0,
  "minimum_next_bid_cents": null,
  "bidding_open": false,
  "result": null
}
```

### Lifecycle

- Drafts can coexist with other sale attempts, including an active auction. A draft has no publication timestamps, snapshot or highest-bid reference.
- Publication requires an English draft, an `available` listing and zero persisted active auctions for that listing. PostgreSQL's partial unique index also enforces the active-auction limit. A repeat publication returns `409 auction_not_draft`. Starts, deadline and snapshot stay fixed. The listing stays available.
- Draft cancellation sets `status: cancelled`, `closed_at` and `cancellation_reason: draft_discarded`. An active auction can be cancelled strictly before its deadline and only while it has zero accepted bids. Published cancellation uses `cancellation_reason: seller_cancelled` and preserves the publication timestamps, terms and snapshot. Cancellation leaves the listing sale state alone and creates no result row.
- Expired auctions remain persisted as `active` until the worker finalizes them. They have effective status `expired`, are absent from the active catalogue and cannot be cancelled. The persisted active row continues to block listing edits and another publication.

### Errors

Errors use `{"error":{"code":"...","message":"..."}}`.

| HTTP | Codes |
| --- | --- |
| `400` | `invalid_request` for an invalid body or filter, `unsupported_format` for a format other than English |
| `401` | `authentication_required` for a missing or inactive session or suspended account |
| `403` | `permission_denied` for an active buyer, disabled membership or suspended storefront. The origin guard can return `cross_origin_denied`. |
| `404` | `not_found` for invalid IDs, absent resources, seller resources outside the caller's scope or nonpublic auction details and photos |
| `409` | `auction_not_draft` for edit or publish, `stale_draft_revision` for a publication using an older revision, `listing_unavailable` for reserved or sold listings, `listing_already_active` for a competing publication, `auction_not_cancellable` for a terminal state, `auction_expired` after the deadline, `auction_has_bids` after a bid |
| `413` | `body_too_large` for an oversized JSON body |
| `500` | `internal_error` for unexpected storage or database failures |
| `503` | `auth_unavailable` for an unavailable session lookup |

## Public catalogue

`GET /api/auctions` returns published English auctions in active storefronts with persisted status `active` and an `ends_at` later than the database statement time. A page returns `{"items":[...],"limit":24,"offset":0,"has_more":false}`. Empty pages use `"items":[]`.

| Parameter | Meaning |
| --- | --- |
| `category_id` | Exact snapshot category ID as a positive decimal string. Find current category IDs by slug using `GET /api/categories`. |
| `q` | Case-insensitive literal substring of the snapshot title, trimmed, up to 120 characters. |
| `min_price_cents`, `max_price_cents` | Inclusive decimal integer bounds, 0 through 9,007,199,254,740,991. Effective price is the highest accepted bid or, when absent, the starting price. |
| `sort` | `newest` by start time descending (default), `ending-soon` by deadline ascending, `price-asc`, `price-desc`, or `most-bids`. Ties use ID descending for newest and ascending for all other sorts. |
| `limit` | 1–50, defaults to 24. |
| `offset` | 0–10,000, defaults to 0. `has_more` indicates whether another page can be requested within this bound. |

Each parameter may appear once. Offset paging has deterministic order for a given database view. Concurrent publication, expiry or changes in bid totals can move auctions between pages. Filters are bound SQL parameters. Sort expressions come from an allowlist. PostgreSQL reads the highest amount through `auctions.current_highest_bid_id` and counts accepted `bids` rows.

## Public detail and photos

`GET /api/auctions/{id}` returns one public auction. The catalogue uses the same item representation without `result`. Drafts and discarded drafts return `404`. A published auction remains accessible by URL after expiry, cancellation or completion while its storefront is active. The storefront identity is the current public ID and name. Material item details come from the frozen snapshot.

```json
{
  "id": "73",
  "listing": {
    "version": 1,
    "title": "Ivory dice set",
    "description": "Complete set with original box.",
    "item_condition": "good",
    "category_id": "4",
    "category_name": "Dice",
    "is_bundle": false,
    "city": "Astana",
    "images": [{ "display_order": 0, "url": "/api/auctions/73/images/0" }]
  },
  "storefront": { "id": "6", "name": "Dice shop" },
  "format": "english",
  "currency_code": "USD",
  "starting_price_cents": 2500,
  "minimum_increment_cents": 250,
  "highest_bid_cents": null,
  "bid_count": 0,
  "minimum_next_bid_cents": 2500,
  "starts_at": "2026-11-26T10:05:00Z",
  "ends_at": "2026-11-27T10:05:00Z",
  "closed_at": null,
  "status": "active",
  "effective_status": "active",
  "bidding_open": true,
  "server_time": "2026-11-26T10:06:00Z",
  "result": null
}
```

`bidding_open` describes auction-level eligibility at `server_time`, independent of the viewer. `minimum_next_bid_cents` is null when no new bid can be accepted, including when the next price would exceed the supported amount range. An active auction with no accepted bids has `highest_bid_cents: null` and a minimum equal to its starting price. An expired auction waiting for finalization has `status: active`, `effective_status: expired` and `bidding_open: false`. The seller and public-detail responses include `result` when an auction ends. Its fields are `outcome` (`winner_selected` or `unsold`), nullable `final_price_cents` and `resolved_at`. Buyer identities and storage keys stay private.

`GET /api/auctions/{id}/images/{position}` and `HEAD` use the auction's snapshotted image position. A successful request returns the actual image media type, length and `X-Content-Type-Options: nosniff`. Positions are zero-based. A missing image or one that belongs to a nonpublic auction returns `404`. Images survive edits to the current listing's photo rows. The [private seller image route](marketplace.md#listing-photos) still requires a seller session.

## Submit a bid

`POST /api/auctions/{id}/bids` requires an active buyer account, an existing buyer profile and verified email. Send `Content-Type: application/json` and one `Idempotency-Key` header. Keys are case-sensitive and accept 8–128 ASCII characters from `A–Z`, `a–z`, `0–9`, `.`, `_`, `~` and `-`. Generate a unique key for each deliberate attempt. The server derives the bidder and timestamp.

```json
{"amount_cents":3000}
```

Send an integer in the inclusive range 1–1,000,000 USD cents for new bids. Same-key replays may return historically accepted amounts above the USD 10,000 product cap. A first bid must meet the starting price. Later bids must meet the accepted high bid plus the minimum increment. The current highest bidder cannot bid again until outbid. Accepted bids are immutable. When the next minimum is outside the supported range, bidding closes for new attempts and the auction still finalizes on schedule.

A new committed bid returns `201`. An eligible buyer who retries the same auction, amount and key receives the original bid with `200`, even after being outbid or after finalization. A replay returns the original state without another audit event or notification. Use public detail for the current price and status.

```json
{"id":"123","auction_id":"42","amount_cents":3000,"accepted_at":"2026-11-26T12:00:00.123456Z"}
```

| HTTP | Code and meaning |
| --- | --- |
| `400` | `invalid_request` for an invalid key, amount or body. `unsupported_format` for an unsupported auction format. |
| `401` | `authentication_required` for absent or inactive sessions, suspended accounts or a missing buyer profile at session lookup. |
| `403` | `permission_denied` for an ineligible role or missing profile discovered in the transaction. `email_verification_required` for unverified buyers. `cross_origin_denied` uses the existing origin guard. |
| `404` | `not_found` for an absent auction or a new bid on a suspended storefront. |
| `409` | `auction_not_active` for an ineligible lifecycle or listing state. `auction_expired` when an active auction reaches its deadline. |
| `409` | `bid_too_low` requires a detail refresh. `already_highest_bidder` and `bid_limit_reached` describe price eligibility. |
| `409` | `idempotency_conflict` when a key has already accepted a different amount. |
| `413` | `body_too_large` when the JSON body exceeds 64 KiB. |
| `500` | `internal_error` for unexpected database or invariant failures. |
| `503` | `bid_retryable` for a transaction timeout, deadlock, serialization conflict or an unconfirmed write commit. `auth_unavailable` for a failed session lookup. |

After a network error, server error or uncertain response, retry the same amount and key to reconcile. A different amount or deliberate new submission uses a new key.

## Bid history and buyer activity

Both routes return `{"items":[...],"limit":24,"offset":0,"has_more":false}`. Pass `limit` from 1 through 50 and `offset` from 0 through 10,000. Each parameter may appear once. Empty pages use `items: []`. Concurrent writes may shift offset pages.

- `GET /api/auctions/{id}/bids` returns accepted bids ordered by `accepted_at DESC, id DESC`. Each item has `id`, `amount_cents`, `accepted_at` and `bidder_label`, which is always `"Anonymous bidder"`. The detail visibility rules also apply to this route.
- `GET /api/buyer/bids` requires an authenticated active buyer. Email verification is required for submitting bids. Each item summarizes the caller's own accepted bids on one auction. Activity is ordered by the buyer's `latest_bid_at DESC`, then auction ID descending. Previously visible auctions remain in the buyer's own history when the storefront is suspended. Use `publicly_visible` to decide whether to show a public link.

```json
{
  "auction_id": "42",
  "listing_title": "Ivory dice set",
  "currency_code": "USD",
  "own_highest_bid_cents": 3000,
  "current_highest_bid_cents": 3500,
  "bid_count": 1,
  "latest_bid_at": "2026-11-26T12:00:00Z",
  "ends_at": "2026-11-27T10:05:00Z",
  "status": "active",
  "effective_status": "active",
  "bidding_status": "outbid",
  "final_price_cents": null,
  "publicly_visible": true
}
```

`bidding_status` is `winning`, `outbid`, `awaiting_finalization`, `won`, `lost` or `closed` when a terminal record has no winning result. These routes keep account IDs, contact details and idempotency keys private.

## Snapshot and transaction invariants

Version 1 stores `version`, `title`, `description`, `item_condition`, numeric `category_id` inside PostgreSQL, `category_name`, `is_bundle`, nullable `city` and `images`. The ordered image array contains `storage_key` and `display_order` per image. The public representation converts the category ID to a decimal string, replaces storage keys with image URLs and uses an empty array for a listing without photos.

Publication, cancellation and draft edits take seller authorization locks, then the listing lock, then the auction lock. Publication captures the listing and images under the listing lock and rereads the expected revision under the auction lock. The publication timestamp sets `starts_at` and `updated_at`. PostgreSQL derives `ends_at` from that time and the requested duration. The existing trigger protects published terms and snapshots.

Bid acceptance locks the buyer's user and profile rows with `FOR SHARE`, then the storefront with `FOR SHARE`, then the auction with `FOR UPDATE`. The storefront lock coordinates bids with suspension. The bid transaction reads listing eligibility without locking the listing row, so it cannot form a listing-to-auction lock cycle with seller writes or finalization. After locking the auction, it checks the idempotency key before testing the lifecycle, deadline or price. A fresh `clock_timestamp()` then determines whether `accepted_at < ends_at`. The same value timestamps the bid, highest-bid pointer update, `bid_accepted` audit event and any outbid notification. The previous highest bidder is determined from the locked pointer. The response confirms acceptance after commit.

Finalization identifies the listing without locking the auction, locks the storefront key, then listing and auction, checks the lifecycle and format, and captures `clock_timestamp()` after both locks. It checks that the pointer agrees with the ledger's highest bid. At or after the deadline it atomically inserts one result, marks the auction ended, reserves the listing and creates an order for a winner, appends `auction_finalized` with a null system actor, and creates winner, loss and seller notifications for eligible recipients. A winning listing remains reserved until its order is paid through the [private payment workflow](payments.md). An unsold listing remains available and can be relisted. Seller and bidder access changes leave accepted bids eligible for the final result.

The Go worker scans immediately on startup and then approximately every two seconds. It walks overdue active English auctions in pages of 16 ordered by deadline and ID, advancing even if a candidate fails. Each pass keeps its original database-time cutoff so new expiries cannot postpone revisiting failed candidates. It uses the active-deadline index predicate, a two-second scan timeout and a separate two-second budget and transaction per auction. Multiple workers can select the same candidate and serialize on the same locks. An already resolved auction becomes a no-op. The worker retries future scans after failures and joins shutdown before the database pool closes.

The visible public detail page uses a single in-flight detail refresh about every four seconds. It refreshes after a confirmed bid, price conflicts, focus, reconnection, or the displayed deadline, and keeps checking expired active auctions. It stops scheduled refreshes for terminal auctions and aborts reads on unmount. Bid history refreshes when the ledger count changes. An uncertain bid can be retried with its original key and amount from the browser tab's session storage, including when the public auction becomes hidden.

Persistent inbox writes share the bid or finalization transaction, so a failed notification write rolls back the business changes. Public WebSocket delivery happens after commit, when clients can reconcile against the new state. See the [private notification API](notifications.md) and [real-time protocol](realtime.md).

## Verification

Set `AUCTIONS_TEST_POSTGRES=1` and the `PG*` connection settings for a disposable PostgreSQL database. Run `go test -race -count=1 ./...` from `backend/`. Auction tests apply migrations in isolated schemas and use temporary image storage. Set `AUTH_TEST_POSTGRES=1` and `MARKETPLACE_TEST_POSTGRES=1` to run the existing database-backed suites too.
