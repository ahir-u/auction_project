# Private orders API

An order records the purchase obligation for a finalized English-auction winner. It freezes the winning buyer, storefront, auction, USD currency, and winning price. The title and any accessible images come from the immutable auction snapshot. The storefront name reflects the current storefront profile.

## Authorization

Use the existing same-origin session cookie. All responses are private with `Cache-Control: no-store`. The winning buyer may read their order, including when the storefront is suspended. An active storefront owner may read all orders for their storefront. An active employee may read orders from listings they authored. A suspended storefront retains access to historical order reads for its active members. Listing and auction management still requires the existing active storefront permissions. Responses omit buyer identities, emails, provider identifiers, merchant IDs, and credentials.

| Request | Response |
| --- | --- |
| `GET /api/buyer/orders` | `200 {"orders":[...],"next_cursor":null}` or a next cursor |
| `GET /api/seller/orders` | Same shape |
| `GET /api/orders/{id}` | `200` with one order |

List routes accept `limit` from 1 to 50, default 20, and an optional `cursor` from the previous response. Orders are sorted by descending ID. The buyer list also accepts `payment=true` to include only orders with a payment attempt. Keep the same filter when following a cursor. IDs and cursors are positive decimal strings. Money is exact integer cents and timestamps use RFC 3339.

```json
{
  "id": "19",
  "auction_id": "73",
  "listing_title": "Ivory dice set",
  "image_urls": ["/api/auctions/73/images/0"],
  "storefront": { "id": "4", "name": "Midas Dice" },
  "amount_cents": 3250,
  "currency_code": "USD",
  "status": "awaiting_payment",
  "payment_status": "not_started",
  "payment_availability": "sandbox",
  "payment_actions": ["checkout"],
  "created_at": "2026-11-27T10:00:00Z",
  "updated_at": "2026-11-27T10:00:00Z",
  "paid_at": null
}
```

An order is `awaiting_payment` or `paid`. `payment_status` reflects the newest attempt or `not_started`. Availability is `sandbox`, `disabled`, `over_limit`, `verification_required`, `manual_review`, or `settled`. `payment_actions` may include `checkout`, `capture`, or `reconcile`. It is empty for sellers and unavailable orders. A capture action still requires a matching checkout token and verified approval from PayPal. Image URLs are omitted from the array when public snapshot images are inaccessible. Missing, invalid, or out-of-scope detail IDs return `404 not_found`. Invalid or repeated list parameters return `400 invalid_request`. Missing sessions return `401 authentication_required`. Wrong account types and disabled memberships on list routes return `403 permission_denied`.

## Finalization and migration

The finalizer locks the storefront key, listing, then auction. It verifies the accepted bid ledger, writes the result, ends the auction, reserves the listing, creates the order, and records the existing audit event and notifications in one transaction. It sends the public auction invalidation after commit. Repeated finalization skips the ended auction. Unsold and cancelled auctions have no orders.

Stop older backend processes before applying migration `000004`. An older finalizer can produce a winner without writing an order. Migration `000004` preserves historical results and creates one awaiting-payment order per consistent reserved English-auction winner. It aborts on inconsistent data, including a winning result with an available listing, a price different from the actual winning bid, an orphan reservation, or an existing sold listing with no payment history. It creates no payment attempts. Rolling back drops reconstructed unpaid orders after checking that there are zero payment attempts and zero paid orders. It keeps reservations and auction history. After any attempted payment, keep the schema and disable provider credentials to stop checkout, or roll forward with a reviewed fix. A refused CLI migration can set the dirty flag. Inspect the schema before changing migration metadata.

The marketplace product cap is USD 10,000. PayPal account and transaction limits can differ. New publications must support a starting bid plus one increment within the cap. New bids cannot exceed it. Historical bids, same-key replays, winning prices, and orders retain their original amounts. A historical order above the cap stays reserved and is visible with `over_limit` availability. [Payment mutation contracts and recovery](payments.md)
