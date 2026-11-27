# Notifications API

Notifications are persistent, private inbox entries for English auctions and Sandbox payments. The backend creates them from accepted bids, finalized results, and confirmed payments. Use relative same-origin URLs with the existing [session cookie](authentication.md). Private responses carry `Cache-Control: no-store`. IDs in JSON are positive decimal strings. Timestamps use RFC 3339.

## Events and payloads

All payloads include `auction_id`, `listing_title`, and `currency`. The title comes from the immutable publication snapshot. The currency is currently `USD`. When present, `amount_cents` is an integer in the safe JavaScript range.

| Event type | Recipients | Additional fields |
| --- | --- | --- |
| `outbid` | The previous highest bidder when another buyer commits a higher bid. | `amount_cents` is the newly accepted higher bid. |
| `auction_won` | The buyer whose accepted bid won. | `amount_cents` is the final winning price. |
| `auction_lost` | Each distinct participating buyer other than the winner. | No additional fields. |
| `payment_completed` | The winning buyer after local capture confirmation. | `order_id` and `amount_cents`. |
| `seller_payment_received` | The active storefront owner and active listing author. | `order_id` and `amount_cents`. Confirms a payment through the simulated platform merchant account. |
| `seller_auction_ended` | The listing author and current storefront owner who have active seller accounts and memberships in the active storefront. | `outcome` is `winner_selected` or `unsold`. `amount_cents` is present only for `winner_selected`. |

The author and owner receive one entry when they are the same person. Employees receive seller notifications only for listings they authored. Seller eligibility is evaluated from database records in the finalization statement. A storefront suspension or membership change can exclude seller recipients while the result and eligible buyer notifications still commit. Accepted bids remain eligible for finalization following an account status change.

An auction win records the auction outcome and opens an awaiting-payment order. Payment completion notifications commit with the paid order and sold listing. See the [payment workflow](payments.md). A buyer can be outbid more than once over the life of one auction.

Example inbox page

```json
{
  "notifications": [
    {
      "id": "108",
      "event_type": "outbid",
      "payload": {
        "auction_id": "73",
        "listing_title": "Ivory dice set",
        "currency": "USD",
        "amount_cents": 2750
      },
      "created_at": "2026-11-27T10:00:00.123456Z",
      "read_at": null
    }
  ],
  "next_cursor": null
}
```

Other payload examples

```json
{
  "auction_won": {
    "auction_id": "73", "listing_title": "Ivory dice set", "currency": "USD", "amount_cents": 3250
  },
  "auction_lost": {
    "auction_id": "73", "listing_title": "Ivory dice set", "currency": "USD"
  },
  "seller_auction_ended": {
    "auction_id": "73", "listing_title": "Ivory dice set", "currency": "USD",
    "outcome": "winner_selected", "amount_cents": 3250
  }
}
```

An unsold seller payload uses `"outcome": "unsold"` and omits `amount_cents`. Payloads contain rendering data only. Clients should render titles as plain text and handle unknown event types with a generic description.

## Endpoints

| Method and path | Request | HTTP 200 |
| --- | --- | --- |
| `GET /api/notifications` | Optional `limit`, `cursor`, and `unread` | `{"notifications":[...],"next_cursor":null}` or an opaque next cursor |
| `GET /api/notifications/unread-count` | No body | `{"unread_count":3}` |
| `PATCH /api/notifications/{id}/read` | No body | `{"id":"108","read_at":"2026-11-27T10:01:00Z"}` |
| `PATCH /api/notifications/read-all` | No body | `{"updated_count":3}` |

The list defaults to 20 rows and accepts a `limit` from 1 through 50. Set `unread=true` to include only rows with `read_at = NULL`, or omit it or supply `unread=false` to include all rows. Items are ordered by `created_at DESC, id DESC`. To fetch the next page, pass the previous response's `next_cursor` as the `cursor` query parameter with the same filter. A cursor is a position in that order. Newer arrivals appear on a fresh first-page request. An empty page is `{"notifications":[],"next_cursor":null}`.

Errors use the existing `{"error":{"code":"…","message":"…"}}` shape. Invalid, duplicate, or unsupported list parameters return `400 invalid_request`. An unauthenticated or suspended account receives `401 authentication_required`. The existing cross-origin guard can return `403 cross_origin_denied` for writes. Reading a missing or other user's notification returns the same `404 not_found`.

## Read-state semantics

Unread count is based on the authenticated recipient's rows with a null `read_at`. Marking one entry as read returns the original timestamp on a repeat request. Both write operations use the database statement clock and clamp new `read_at` values to at least `created_at`, including after a backward clock adjustment.

Read-all updates rows visible to the statement that are still unread when updated. `updated_count` is the number of rows changed by that statement. Notifications inserted concurrently may remain unread. The browser refreshes the inbox and unread count after a successful write.

## Transaction and authorization boundaries

The outbid insert follows the accepted bid, highest-bid pointer update and audit event under the existing auction lock. First bids, rejected bids and same-key replays produce no notification. After a commit with an uncertain HTTP outcome, a same-key replay can return the committed bid without another notification.

Finalization locks the listing then auction, persists the result and listing sale state, and appends the audit event before inserting result notifications. A set-based insert expands the distinct accepted bidders and eligible seller recipients. Competing finalizers see the ended auction under the lock and skip the writes. A notification insert or commit failure rolls back the corresponding auction changes. The existing public WebSocket invalidation is emitted only after a confirmed commit. A restart can interrupt public invalidation delivery, while committed inbox entries remain available from PostgreSQL.

Notification inserts use the existing recipient foreign key, which acquires a user key-share lock. This is compatible with the shared user locks used by bidding and seller authorization. The writers take no additional explicit user or listing row locks after the auction lock. Email verification may briefly hold an exclusive user lock, and its transactions do not acquire listing or auction locks. [PostgreSQL row lock compatibility](https://www.postgresql.org/docs/18/explicit-locking.html#LOCKING-ROWS)

The API takes the recipient from the active authenticated session on each request. Email verification and seller workspace access are independent of inbox access. All inbox reads and updates filter on that recipient. Historic entries remain available to active accounts even when an auction is hidden. Following an inbox link uses the regular auction visibility rules. Public WebSocket messages contain no notification payloads or unread counts.

## Browser synchronization and limits

The authenticated navigation fetches the unread count after authentication. While visible, it refreshes approximately every ten seconds, on focus, on reconnect, after read actions and when the inbox opens. The open inbox refreshes its current page. An auction detail page can also request private REST reconciliation after a public auction invalidation. Requests are coalesced per resource. The browser aborts requests and discards cached data when the authenticated identity changes. Open tabs receive a local session-change signal and fetch the current session again.

There is no historical backfill. Cancellation does not generate an inbox entry. The list and count are separate snapshots and may diverge briefly as transactions commit. New entries above an older page's cursor are visible on the first page. The MVP provides server-generated in-app delivery and read state. A future authenticated stream can send a private `notifications.changed` invalidation and reuse the same REST endpoints.
