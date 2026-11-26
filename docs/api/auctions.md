# Auctions API

The same-origin API uses the existing [authentication session](authentication.md) for seller routes. IDs in paths and JSON are canonical positive decimal strings. Monetary fields are integer USD cents. Timestamps use RFC 3339 and come from PostgreSQL. Responses carry `Cache-Control: no-store`.

## Seller routes

| Method and path | Success | Behavior |
| --- | --- | --- |
| `GET /api/seller/auctions` | `200` | Array of the seller's drafts, active auctions and history. Ordered by creation time, then ID, both descending. |
| `GET /api/seller/auctions/{id}` | `200` | One seller auction. |
| `POST /api/auctions` | `201` | Creates a draft and sets `Location: /api/seller/auctions/{id}`. |
| `PATCH /api/auctions/{id}` | `200` | Updates the supplied terms of a draft. |
| `POST /api/auctions/{id}/publish` | `200` | Publishes a draft and starts its countdown immediately. Send an empty body. |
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

Only `english` is supported. `dutch`, `sealed_first_price`, `vickrey` and other format values return `unsupported_format`. Starting price and minimum increment each range from 1 through 100,000,000 cents. This cap keeps terms within the JavaScript safe integer range and leaves room for bid increments. Duration is an integer between 3,600 and 2,592,000 seconds inclusive. The seller workspace offers 24-hour, 3-day and 7-day presets. USD is assigned by the server.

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
  "can_cancel": true
}
```

### Lifecycle

- Drafts can coexist with other sale attempts, including an active auction. A draft has no publication timestamps, snapshot or highest-bid reference.
- Publication requires an English draft, an `available` listing and zero persisted active auctions for that listing. PostgreSQL's partial unique index also enforces the active-auction limit. A repeat publication returns `409 auction_not_draft`. Starts, deadline and snapshot stay fixed. The listing stays available.
- Draft cancellation sets `status: cancelled`, `closed_at` and `cancellation_reason: draft_discarded`. An active auction can be cancelled strictly before its deadline and only while it has zero accepted bids. Published cancellation uses `cancellation_reason: seller_cancelled` and preserves the publication timestamps, terms and snapshot. Cancellation leaves the listing sale state alone and creates no result row.
- Expired auctions can remain persisted as `active` until the finalization worker exists. They have effective status `expired`, are absent from the active catalogue and cannot be cancelled. The persisted active row continues to block listing edits and another publication.

### Errors

Errors use `{"error":{"code":"...","message":"..."}}`.

| HTTP | Codes |
| --- | --- |
| `400` | `invalid_request` for an invalid body or filter, `unsupported_format` for a format other than English |
| `401` | `authentication_required` for a missing or inactive session or suspended account |
| `403` | `permission_denied` for an active buyer, disabled membership or suspended storefront. The origin guard can return `cross_origin_denied`. |
| `404` | `not_found` for invalid IDs, absent resources, seller resources outside the caller's scope or nonpublic auction details and photos |
| `409` | `auction_not_draft` for edit or publish, `listing_unavailable` for reserved or sold listings, `listing_already_active` for a competing publication, `auction_not_cancellable` for a terminal state, `auction_expired` after the deadline, `auction_has_bids` after a bid |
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

Each parameter may appear once. Offset paging has deterministic order for a given database view. Concurrent publication, expiry or changes in bid totals can move auctions between pages. Filters are bound SQL parameters. Sort expressions come from an allowlist. PostgreSQL derives the highest amount and bid count from accepted `bids` rows.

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

`bidding_open` describes lifecycle eligibility at `server_time`. Bid submission is outside this release. For an expired auction waiting for finalization, `status` remains `active`, `effective_status` is `expired` and `bidding_open` is false. An ended auction has `status: ended`. When its recorded result exists, `result` contains `outcome` (`winner_selected` or `unsold`), `final_price_cents` (null for unsold) and `resolved_at`. Buyer identities, bid identifiers and storage keys are private.

`GET /api/auctions/{id}/images/{position}` and `HEAD` use the auction's snapshotted image position. A successful request returns the actual image media type, length and `X-Content-Type-Options: nosniff`. Positions are zero-based. A missing image or one that belongs to a nonpublic auction returns `404`. Images survive edits to the current listing's photo rows. The [private seller image route](marketplace.md#listing-photos) still requires a seller session.

## Snapshot and transaction invariants

Version 1 stores `version`, `title`, `description`, `item_condition`, numeric `category_id` inside PostgreSQL, `category_name`, `is_bundle`, nullable `city` and `images`. The ordered image array contains `storage_key` and `display_order` per image. The public representation converts the category ID to a decimal string, replaces storage keys with image URLs and uses an empty array for a listing without photos.

Publication, cancellation and draft edits follow seller authorization records → listing row → auction row. The listing lock serializes material edits and image changes with publication, and serializes competing auctions for the same listing. The auction row lock protects state and coordinates with future bid acceptance. Publication rereads the listing, category and ordered image metadata under the listing lock, then captures `clock_timestamp()`. The same clock value sets `starts_at` and `updated_at`. `ends_at` is that value plus the configured duration. The existing schema trigger protects published terms and snapshots from subsequent changes. Each later publication captures its own snapshot.

Cancellation reads PostgreSQL's current time and checks accepted bids after taking the auction lock. Future bid acceptance must lock that same auction row, check the persisted status and the database deadline under lock, and commit an accepted bid before reporting success. Future finalization must acquire the listing lock before the auction lock when both are needed. It records the result and reserves the listing only for a winning outcome.

`auction_events` records `auction_published` with `from_status: draft`, and `auction_cancelled` with `from_status` and `reason`. Each event uses the authenticated actor and the captured transition timestamp. Event insertion and the transition commit together.

## Verification

Set `AUCTIONS_TEST_POSTGRES=1` and the `PG*` connection settings for a disposable PostgreSQL database. Run `go test -race -count=1 ./...` from `backend/`. Auction tests apply migrations in isolated schemas and use temporary image storage. Set `AUTH_TEST_POSTGRES=1` and `MARKETPLACE_TEST_POSTGRES=1` to run the existing database-backed suites too.
