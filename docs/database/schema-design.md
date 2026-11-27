# Auction Platform — Database Design and Invariants

**Version:** v0.7, orders and sandbox payment attempts
**Baseline:** Team-approved v0.4, 2026-11-23, preserved by migration 000001 and the v0.4 decision log.
**Scope:** PostgreSQL schema for the Fall English-auction MVP, with documented extension points for Dutch, sealed first-price and Vickrey auctions.

## 1. Approved choices carried into this draft

| Area | Decision |
| --- | --- |
| Backend | Go modular monolith, one authoritative PostgreSQL database |
| Identifier | Auto-incrementing `BIGINT` identity primary keys, not UUIDs |
| Money | USD only for MVP; integer cents (`BIGINT`) |
| Time | `TIMESTAMPTZ`; authoritative database/server-side deadline |
| Seller/buyer | Separate buyer and seller account types using one `users` table |
| Storefronts | One storefront to many seller accounts; owner/employee permission split |
| Listings | One physical item or one indivisible bundle per listing; sequential auction attempts |
| Editing | Drafts editable; published auction terms and historical snapshot immutable |
| English auction | Immediate publication, seller-selected fixed duration and minimum increment; no reserve/proxy/anti-sniping |
| Deadline | Hard deadline; bids are not accepted at or after `ends_at` |
| Outcome | `winner_selected` or `unsold`, stored separately from `ended` lifecycle status |
| Cancellation | Seller may cancel before the first accepted bid, never afterward |
| Payments | The winning result creates an awaiting-payment order. A verified Sandbox capture completes the purchase. |

## 2. Scope and entities

The executable schema contains 17 tables. The first 13 form the v0.4 baseline.

1. `users` — shared credentials, identity, account type, verification and suspension.
2. `buyer_profiles` — buyer-specific public nickname.
3. `storefronts` — seller-facing shop identity and moderation state.
4. `seller_profiles` — one membership per seller; `owner` or `employee`.
5. `categories` — classification for listings.
6. `listings` — physical single item or bundle, storefront ownership, creator, sale availability.
7. `listing_images` — ordered photo metadata/storage keys.
8. `favorites` — buyer's saved listings.
9. `auctions` — a sale attempt, configuration, lifecycle, highest accepted bid and frozen listing snapshot.
10. `bids` — accepted bid ledger with retry-idempotency keys.
11. `auction_results` — exactly one result per finalized auction, once inserted.
12. `auction_events` — append-only lifecycle audit trail.
13. `notifications` — persistent private inbox for auction and payment events and read state.
14. `sessions` — expiring server-side authentication sessions, added in v0.5.
15. `email_verification_tokens` — one outstanding verification token per user, added in v0.6.

16. `orders` — immutable winning-auction purchase terms and paid state, added in v0.7.
17. `payments` — durable PayPal Sandbox attempts, provider references and reconciliation state, added in v0.7.

The scope excludes shipping, seller payouts, refunds, reserve prices, employee-grant configuration, proxy bids, bidding deposits, and format-specific Dutch/sealed rules. The `format` column recognizes the intended four mechanisms but the initial Go API must **reject every format other than `english`** until its rules are implemented and tested.

The Go backend emits public auction invalidations after successful commits. PostgreSQL remains authoritative for bids and results, and the WebSocket transport uses no additional tables. [Real-time auction architecture](../api/realtime.md)

## 3. Principal entity boundaries

### Accounts and roles

A `users` row has `account_type` in `buyer`, `seller`, or `admin`. `buyer_profiles` has a fixed type of `buyer`, and `seller_profiles` has a fixed type of `seller`. Each profile references `(users.id, users.account_type)` so PostgreSQL prevents an account from acquiring the wrong profile type.

The database does **not** automatically require an account to have a corresponding profile at every moment. The registration workflow must create the user and profile in the **same transaction**; incomplete users must not be treated as fully onboarded. An `admin` account has no buyer/seller profile in this model.

At most one **active** storefront owner is allowed per storefront because of a partial unique index on owner role and active membership status. **At least one owner** cannot be guaranteed by that index; storefront creation and owner-membership creation must be one transaction. Disabled members (including former owners) retain membership rows and historical listing authorship. An owner-replacement/transfer operation must leave an active owner by the end of its transaction; the partial index alone does not ensure one exists. Moving a seller profile between storefronts is intentionally not supported when authored listings would lose referential integrity.

Permissions checked by Go:

| Operation | Owner | Active employee |
| --- | --- | --- |
| Create listing in storefront | Yes | Yes |
| Edit own listing, when eligible | Yes | Yes |
| Edit another member's listing, when eligible | Yes | No |
| Cancel eligible auction | Yes | Own listing only |
| Edit storefront or memberships | Yes | No |
| Read historical orders | Storefront orders | Listings authored by the employee |

The database's composite foreign key `(listings.created_by_seller_id, listings.storefront_id)` ensures that a listing creator is a member of its owning storefront. Application authorization also checks the seller membership and user/storefront statuses are active. Historical order reads require an active account and active membership and remain available while the storefront is suspended. A seller account cannot place bids because `bids.bidder_id` references `buyer_profiles`.

### Authentication sessions (v0.5)

Migration 000002 adds a many-to-one relationship from `sessions` to `users`. Deleting a user cascades to their sessions. Each session has an identity key and a unique 32-byte SHA-256 token digest. The browser holds the random token. PostgreSQL requires finite timestamps with expiration strictly after creation. The application issues sessions for 24 hours and checks expiration on every authenticated request.

The user index supports finding and revoking a user's sessions. The expiration index supports bounded cleanup. Rolling back migration 000002 drops the session table and its indexes, constraints, and identity sequence. Accounts, profiles, storefronts, and auction data remain available at v0.4.

### Email verification (v0.6)

Migration 000003 adds `email_verification_tokens`. The unique user reference allows one outstanding token per user and cascades on user deletion. The token is bound to the issued email address and stored only as a unique 32-byte digest. Finite timestamps with expiration after issuance are required. The expiry index supports bounded cleanup.

Registration persists the first token with the account and session. Verification and resend lock the user row before consuming or replacing a token. After acquiring the lock, verification checks the digest, current email, account status, and expiry. It consumes the token and sets `users.email_verified_at` and `updated_at` in the same transaction. Resend uses the previous issuance timestamp for its minimum cooldown. SMTP runs after the database transaction finishes.

Rolling back migration 000003 removes outstanding tokens and their indexes, constraints, and identity sequence. Existing verification timestamps, accounts, sessions, and auction data remain in the earlier tables.

### Listings and auction attempts

A listing is a *lot*, not inventory. `is_bundle` indicates whether that lot consists of several things, but the bundle is sold as one item to one winner. There is no component or multi-quantity table in the MVP.

`listings.sale_state` is:

- `available` — no unresolved winning sale; may have one currently active auction.
- `reserved` — a winning order awaits payment and keeps the listing unavailable for publication.
- `sold` — a verified capture has paid the order. The listing stays unavailable for publication.

The partial unique index `auctions_one_active_per_listing_uq` enforces **at most one `active` auction per listing**, even under competing publication requests. It does **not** by itself enforce the `reserved`/`sold` restriction: publishing must lock and inspect the listing row within a transaction. A draft can coexist with an active or reserved listing, but cannot be published until the listing is eligible.

Editing material listing details/images is allowed only if the listing is neither reserved/sold nor used by an active auction. Even if an active auction has zero bids, the seller **must cancel it first**; editing the published auction's source listing in place is forbidden. Ended-unsold or cancelled listings may be revised before another auction.

### Published listing snapshots

When publishing, Go constructs `listing_snapshot` as a versioned JSONB object and writes it atomically with auction publication. Example payload:

```json
{
  "version": 1,
  "title": "Custom Dungeon Adventure Set",
  "description": "Handmade terrain, story booklet and dice",
  "item_condition": "new",
  "category_id": 12,
  "category_name": "D&D Accessories",
  "is_bundle": true,
  "city": "Astana",
  "images": [
    { "storage_key": "listings/123/front.webp", "display_order": 0 }
  ]
}
```

PostgreSQL checks that the snapshot is a JSON object containing `"version": 1`; **Go validates the full snapshot content and schema**. A trigger prevents changing the snapshot or auction terms after publication. Historical auction screens must read this frozen snapshot rather than current listing fields. Object storage must retain referenced images for the supported history-retention period; retaining a storage key alone is insufficient if the image is deleted.

The live listing can be revised after an unsuccessful auction; a later auction freezes a fresh snapshot. The `(listing_id, display_order)` image-order uniqueness constraint is **deferrable initially deferred**, so positions may be swapped within one transaction; the final ordering must be unique when the transaction commits.

## 4. Lifecycle and pricing

```mermaid
stateDiagram-v2
    [*] --> draft
    draft --> active: publish immediately
    draft --> cancelled: discard
    active --> cancelled: no accepted bids
    active --> ended: deadline/finalization
    ended --> [*]
    cancelled --> [*]
```

`draft`, `active`, `ended` and `cancelled` are the persisted statuses. `winner_selected` and `unsold` are result outcomes, not statuses. There is no durable `closing` state.

- A draft has no `starts_at`, `ends_at` or listing snapshot.
- Publication fixes its deadline and snapshot; time starts **immediately**. PostgreSQL enforces `ends_at = starts_at + make_interval(secs => duration_seconds)` for every published auction.
- `active` + `clock_timestamp() >= ends_at` is **already closed for bidding**, even if the periodic worker has not yet changed the status to `ended`.
- An `ended` English auction cannot have `closed_at < ends_at`; finalization writes its `auction_results` row in the **same transaction**. Future Dutch auctions may close early under their own mechanism.
- A `cancelled` auction has no ordinary result row.
- A no-bid expired auction becomes `ended` + `unsold`; the listing remains available.
- A valid winning auction becomes `ended` + `winner_selected`. The finalizer reserves the listing and creates an order.

The database also rejects deletion of **any non-draft auction**, even one without bids or audit rows. Deleting an unused draft remains permissible if no referencing rows block it. The SQL guards status shape and transition direction, but **cross-table requirements** (e.g., `ended` must have one result, `cancelled` must have none, `reserved` requires a winning outcome) must be guaranteed by the domain service's transaction and integration tests. The result table's primary key prevents two result rows for the same auction.

### English bidding

An accepted bid must satisfy:

1. User is an active, email-verified buyer and is eligible under current business rules.
2. Auction is `active`, format `english`, with `database_clock < ends_at`.
3. If there are no accepted bids: `amount_cents >= starting_price_cents`.
4. Otherwise: `amount_cents >= highest_bid.amount_cents + minimum_increment_cents`.
5. Amount is expressed in USD cents as an integer; seller-configured minimum increment is positive.
6. The same idempotency key for the same auction and buyer returns the prior result; a retry with a different amount is a request conflict.
7. If the requesting buyer already holds `current_highest_bid_id`, reject a **new** bid from that buyer (no self-outbidding in the MVP).
8. A bid cannot be withdrawn or modified after acceptance.

There is no reserve price, automatic bidding, anti-sniping extension or flexible bid cancellation in the MVP. The frontend countdown is informative only. For first bid and minimum increments, the Go service uses integer math and validates overflows.

When two eligible bids have the same amount, the first **committed accepted bid** under the row lock wins the price position; the second fails the increased minimum. We do not assign a winner based solely on a potentially equal client timestamp. Future sealed-bid ties require a separate product policy before implementation.

## 5. Transactional algorithms and lock ordering

### Bid placement

```text
BEGIN READ COMMITTED
lock buyer user and profile rows FOR SHARE, then recheck buyer eligibility
lock the auction storefront FOR SHARE
lock the auction FOR UPDATE
check (auction_id, bidder_id, idempotency_key) for same-amount replay or conflict
recheck format, lifecycle, storefront visibility and listing availability
capture clock_timestamp() once and require captured_time < ends_at
read the current bid from current_highest_bid_id and enforce bidder and price rules
INSERT bid using captured_time
UPDATE current_highest_bid_id and updated_at
INSERT bid_accepted audit event
INSERT outbid notification for the displaced bidder when applicable
COMMIT
```

Read the database wall clock after the locks. `now()` reports transaction start time and could allow a bid that waited until the deadline. Keep `accepted_at` identical to the tested instant. Reconcile a retry before checking the current auction state so an eligible buyer can recover an accepted bid's identity after expiry or a higher bid. New bids range from 1 to 1,000,000 USD cents. This USD 10,000 product limit keeps new auctions payable. Check increments against the available headroom before adding. Same-key replays and finalization preserve historical bid amounts.

### Expiry and finalization

```text
identify the listing ID without locking the auction
BEGIN READ COMMITTED
lock the storefront key FOR KEY SHARE
lock the listing FOR UPDATE, then the auction FOR UPDATE
recheck that the auction is active and English
capture clock_timestamp() once and require captured_time >= ends_at
verify current_highest_bid_id against the ordered accepted ledger
INSERT one result with resolved_at
UPDATE auction status to ended, closed_at and updated_at
UPDATE listing to reserved for a winner, otherwise leave it available
INSERT awaiting_payment order for the winning result
INSERT auction_finalized audit event with a NULL actor
INSERT buyer result and eligible seller notifications
COMMIT
```

Both transactions use fresh statements under their locks. Seller operations acquire authorization locks, then listing, then auction. Bidding takes buyer eligibility and storefront locks before the auction, and reads listing state without acquiring a listing lock. Finalization protects the storefront foreign key before locking listing then auction, the same row order used by publication and cancellation. These orders allow cancellation, first bid and finalization to serialize without a listing-to-auction lock cycle.

The in-process worker uses the active deadline index to discover overdue English auctions even after downtime. It processes each candidate in a bounded transaction, revisits failures on later passes, and stops before the pool closes. An ended record is a no-op for competing workers. The winner’s order keeps the listing reserved until payment completion. Storefront suspension or later buyer ineligibility leaves already accepted bids intact.

The ledger, pointer, audit event and notifications commit together with any result and listing changes. Persistent notification inserts take user key-share locks compatible with the shared user locks in bidding and seller authorization. Seller recipient selection reads the authorization records without taking additional row locks. Public auction invalidations run after commit. See the [auctions API](../api/auctions.md) and [private notification API](../api/notifications.md).

### Cancellation

Lock the listing (if touching its metadata) and auction in the documented order. Check authorization and whether any bid exists while holding the auction row lock. If no accepted bids, transition `active -> cancelled`; otherwise reject. The trigger also rejects attempts to cancel an active auction after bids exist. `draft -> cancelled` is permitted without a result.

### Publication

Lock the listing, then the draft auction. Verify the seller role, match the caller’s expected `updated_at` revision under lock, and require an available listing with no active sale attempt. Validate that starting price plus one increment fits within the product cap. Read the listing and image rows, construct the snapshot, write `starts_at`, `ends_at`, `listing_snapshot`, and `status = active` atomically. The partial unique index is a second line of defense against competing active publications. Do not send the public event until commit.

### Orders and payment attempts (v0.7)

An order references one immutable winning result. Its identity, buyer, storefront, price, currency, and creation time are immutable. The insert guard validates the winning bid against the accepted ledger and the reserved listing. Payment attempts reference the order's immutable amount and currency through a composite foreign key. Provider order and capture IDs and request UUIDs are unique. Partial unique indexes cap unresolved attempts and completed attempts at one each per order. Terminal attempts and historical orders cannot be deleted through ordinary SQL.

Payment processing uses a per-order session advisory lock across provider interactions. When a transaction needs several domain records, it acquires buyer authorization locks first when applicable, then listing, order, and attempt. Provider requests occur after local intent commits and before the short local confirmation transaction. A verified completion commits the capture, order, listing, audit event, and notifications together. The service can reconcile completion by provider order ID after an uncertain database or network outcome. [Orders API](../api/orders.md) · [Payment state machine and recovery](../api/payments.md)

Migration 000004 backfills consistent historical winners without creating payment history. Orders above the product cap preserve their historical price with checkout disabled. The down migration refuses to drop any payment history, including unresolved attempts. The migration can be reversed before payment activity while leaving reservations and auction results intact.

## 6. What PostgreSQL enforces directly

| Guarantee | Enforcement |
| --- | --- |
| Unique IDs | Identity primary keys |
| Case-insensitive unique emails | Unique functional index on `lower(email)` |
| Buyer and seller profile account type | Composite FKs to `(users.id, users.account_type)` |
| Listing author belongs to storefront | Composite FK to `seller_profiles` |
| At most one **active** storefront owner | Partial unique index on `seller_profiles.storefront_id` filtered to `role = owner AND membership_status = active` |
| At most one active auction per listing | Partial unique index on `auctions.listing_id` |
| Valid positive amounts and auction time fields | `CHECK` constraints, including equality between duration and calculated deadline and prohibition on early English completion |
| USD-only denomination | `currency_code = 'USD'` check |
| Fixed published auction terms | Auction update trigger |
| Preserve non-draft auction history | Auction `BEFORE DELETE` trigger |
| Image display-order swaps | Deferrable unique constraint, validated at commit |
| No seller cancellation after bids | Auction update trigger, plus service transaction |
| Same-auction highest and winning bid references | Composite foreign keys to `bids(auction_id, id)` |
| One immutable outcome per auction | Result PK + append-only trigger |
| Accepted bid history cannot be edited/deleted | Append-only trigger |
| Idempotent request identity | Unique `(auction_id, bidder_id, idempotency_key)` |

## 7. What Go must enforce transactionally

- Account on-boarding creates a matching buyer/seller profile; storefront on-boarding creates an owner.
- Only owners can manage all storefront listings; employees manage only their own while membership is active.
- Email verification, account suspension, storefront suspension and eligible buyer checks.
- Listing edits are refused while auction is active or sale is reserved/sold.
- A reserved/sold listing cannot be published again.
- Seller-configurable duration, bid increment and other allowed range UX rules.
- Bid acceptance follows current price and deadline under an auction-row lock; reject new bids from the current highest bidder, but return an earlier accepted response for a matching idempotent retry.
- Finalization creates the correct result and changes all affected states atomically.
- No result for cancelled auctions; exactly one result for ended auctions.
- Immutable snapshots contain all expected material fields and reference retained images.
- Only English auctions can be published/bid on until format-specific validation is designed.
- Auction/event notifications contain no protected user data or future sealed-bid values.

Database constraints are defense in depth, **not a complete substitute** for service-level validation and authorization.

## 8. Indexes and query access patterns

- `auctions (ends_at, id) WHERE status = 'active'`: scan overdue auctions efficiently.
- `auctions (listing_id) WHERE status = 'active'`: enforce one active sale attempt.
- `bids (auction_id, amount_cents DESC, accepted_at, id)`: highest-bid lookup and stable history order.
- `bids (bidder_id, accepted_at DESC)`: buyer bidding history.
- `listings (category_id, created_at DESC)`, `(storefront_id, created_at DESC)`: catalogue and seller dashboard.
- `auction_events (auction_id, created_at, id)`: auction audit timeline.
- `notifications (user_id, created_at DESC)`, unread partial index: inbox.

The initial catalogue can query relational data; dedicated full-text search indexes are deferred until search requirements and usage justify them.

## 9. Open points that are *not* yet approved

1. **Exact duration presets:** SQL allows 1 hour–30 days; frontend could initially present 24h, 3d and 7d. Confirm product-specific limits with the team.
2. **Product condition vocabulary:** `new`, `like_new`, `good`, `fair`, `poor` is a draft taxonomy. Confirm labels and category-specific fields with UX.
3. **Seller membership transfers:** current design assumes one storefront per seller account; future transfer/multi-store memberships would need a separate membership table and changes to author-history constraints.
4. **Registration and admin model:** buyer/seller mutual exclusivity is a current team preference and can be relaxed later; `admin` is provisionally a distinct account type. Authentication cookie/token details are outside this schema.
5. **Public API BIGINT IDs:** recommend decimal strings in JSON to avoid JavaScript's 2^53-1 integer limit, but align with frontend lead before committing to a DTO contract.
6. **Media:** object storage provider, retention policy and signed upload flow are pending.
7. **Sealed/Vickrey:** privacy rules, one-or-many submissions, tie breaking, pricing with one bidder, and bid storage/encryption must be specified before implementation.
8. **Fulfillment and unpaid reservations:** Sandbox purchase completion is implemented. Shipping, payment deadlines, and automatic release of unpaid reservations are outside this workflow.
9. **Auction results and price snapshots:** values are immutable once written; exceptional admin corrections would need an auditable, explicitly designed process rather than arbitrary UPDATEs.

## 10. Suggested implementation order and validation

1. Review this schema with the backend teammate and frontend lead; approve the open product taxonomy/API questions.
2. Add versioned migration(s) **on a dedicated feature branch** (never edit or push `main` directly). `schema.sql` is a *review artifact*, not a migration that has been applied.
3. Apply migrations against a fresh PostgreSQL dev instance, verify rollback strategy, and insert representative seller, buyer, storefront, listing, auction and bid records.
4. Test failures: duplicate active auction, author outside storefront, mismatched winning bid, duplicate idempotency key, invalid account type, invalid money/status, mutation of append-only records, duration/deadline mismatch, early English closure, non-draft deletion. Test a disabled owner being replaced without permitting two active owners, and image-order swaps within a transaction.
5. Implement the Go transactional bid/closure paths and race tests: simultaneous bids, deadline crossing while waiting on row lock, retry after success, rejecting self-outbidding, closing twice, cancellation-versus-bid, publication-versus-publication and listing reserve versus republish. Verify a captured timestamp is reused for bid acceptance and for all finalization writes.
6. Define frontend API responses and WebSocket events; reconcile existing frontend mock identifiers/prices with backend IDs/cents.

## 11. v0.4 decision log — frozen baseline

Accepted from the external review:

- Permit a replacement **active** storefront owner while preserving disabled former-owner memberships.
- Use `now()` for normal creation/update defaults; add `updated_at` to buyer and seller profiles.
- Require the Go service to capture `clock_timestamp()` once **after locking** for bid acceptance and finalization, explicitly writing accepted/resolved/closed/audit times.
- Disallow the current highest bidder from placing a fresh self-outbid; correctly replay an existing idempotent request first.
- Make listing-image display-order uniqueness deferrable to support swaps.
- Block deletion of any auction beyond `draft`.
- Require duration/deadline equality and prevent English finalization earlier than its deadline.

Explicitly deferred: cached highest-price and bid-count columns, speculative index tuning, and advisory worker locks. The existing same-auction highest-bid foreign key, append-only ledger and transaction lock discipline remain unchanged.

**Frozen means approved as the implementation design, not proven in production.** Before the first migration, execute the DDL against the project's PostgreSQL version and run the constraint and concurrency tests from §10. Any subsequent change requires an explicit versioned amendment rather than silent edits to v0.4.

**No repository branch, commit, PR, or live database has been changed by creating this review package.**
