# Auction Platform — Entity Relationship Diagram (schema v0.6)

Schema v0.6 adds email verification tokens to v0.5 sessions and the approved v0.4 **English-auction MVP** baseline. IDs are PostgreSQL `BIGINT GENERATED ALWAYS AS IDENTITY` on root entities; child profile and junction tables inherit their identifiers from parent rows. Amounts are integer **USD cents**; timestamps are `TIMESTAMPTZ`.

```mermaid
erDiagram
    USERS ||--o| BUYER_PROFILES : "buyer account"
    USERS ||--o| SELLER_PROFILES : "seller account"
    USERS ||--o{ AUCTION_EVENTS : "acts in"
    USERS ||--o{ SESSIONS : "authenticates through"
    USERS ||--o| EMAIL_VERIFICATION_TOKENS : "has outstanding token"
    USERS ||--o{ NOTIFICATIONS : "receives"
    STOREFRONTS ||--o{ SELLER_PROFILES : "has members"
    STOREFRONTS ||--o{ LISTINGS : "owns"
    SELLER_PROFILES ||--o{ LISTINGS : "creates"
    CATEGORIES ||--o{ LISTINGS : "classifies"
    LISTINGS ||--o{ LISTING_IMAGES : "has"
    LISTINGS ||--o{ AUCTIONS : "has attempts"
    BUYER_PROFILES ||--o{ BIDS : "places"
    AUCTIONS ||--o{ BIDS : "accepts"
    AUCTIONS ||--o| AUCTION_RESULTS : "resolves to"
    BIDS o|--o| AUCTION_RESULTS : "winning bid"
    BIDS o|--o| AUCTIONS : "current highest"
    BUYER_PROFILES ||--o{ FAVORITES : "saves"
    LISTINGS ||--o{ FAVORITES : "is saved"
    AUCTIONS ||--o{ AUCTION_EVENTS : "records"

    USERS {
        bigint id PK
        text email UK
        text password_hash
        text account_type
        text status
        timestamptz email_verified_at
    }
    BUYER_PROFILES {
        bigint user_id PK,FK
        text nickname
        timestamptz updated_at
    }
    SELLER_PROFILES {
        bigint user_id PK,FK
        bigint storefront_id FK
        text role
        text membership_status
        timestamptz updated_at
    }
    SESSIONS {
        bigint id PK
        bigint user_id FK
        bytea token_hash UK
        timestamptz created_at
        timestamptz expires_at
    }
    EMAIL_VERIFICATION_TOKENS {
        bigint id PK
        bigint user_id FK, UK
        text email
        bytea token_hash UK
        timestamptz created_at
        timestamptz expires_at
    }
    STOREFRONTS {
        bigint id PK
        text name
        text city
        text status
    }
    CATEGORIES {
        bigint id PK
        text name
        text slug UK
    }
    LISTINGS {
        bigint id PK
        bigint storefront_id FK
        bigint created_by_seller_id FK
        bigint category_id FK
        text title
        text item_condition
        boolean is_bundle
        text sale_state
    }
    LISTING_IMAGES {
        bigint id PK
        bigint listing_id FK
        text storage_key
        int display_order
    }
    FAVORITES {
        bigint buyer_id PK,FK
        bigint listing_id PK,FK
    }
    AUCTIONS {
        bigint id PK
        bigint listing_id FK
        text format
        text status
        varchar currency_code
        bigint starting_price_cents
        bigint minimum_increment_cents
        int duration_seconds
        timestamptz starts_at
        timestamptz ends_at
        timestamptz closed_at
        bigint current_highest_bid_id FK
        jsonb listing_snapshot
    }
    BIDS {
        bigint id PK
        bigint auction_id FK
        bigint bidder_id FK
        bigint amount_cents
        text idempotency_key
        timestamptz accepted_at
    }
    AUCTION_RESULTS {
        bigint auction_id PK,FK
        text outcome
        bigint winning_bid_id FK
        bigint final_price_cents
        timestamptz resolved_at
    }
    AUCTION_EVENTS {
        bigint id PK
        bigint auction_id FK
        bigint actor_user_id FK
        text event_type
        jsonb details
    }
    NOTIFICATIONS {
        bigint id PK
        bigint user_id FK
        text event_type
        jsonb payload
        timestamptz read_at
    }
```

## Reading the diagram

- A `users` row can have a buyer or seller profile, **not both**. This exclusivity is enforced using the profile's fixed `account_type` plus a composite foreign key to `users`.
- A seller belongs to one storefront in this MVP model. Storefronts have at most one **active** owner and can have many employees; disabling a membership retains authorship history and permits an active replacement owner.
- A listing belongs to a storefront and represents one indivisible item or bundle. One listing can have many **sequential** auction attempts, but only one `active` attempt at once.
- The image-order uniqueness constraint is deferrable, allowing display-order swaps within a transaction. Published auctions cannot be deleted and English auctions cannot end before their deadline.
- New English bids from the current highest bidder are rejected; idempotent replays return their prior result.
- The bid ledger is append-only; `auctions.current_highest_bid_id` is a same-auction reference for English auctions, not a replacement for bid history.
- The outcome is separate from the auction lifecycle. A selected winner is **not** a completed payment or order.
- `auction_results.winning_bid_id` is nullable for unsold auctions and is checked against the same auction through a composite foreign key.
- `notifications` is a supporting/later-MVP table. Future `orders` and `payments` are deliberately **not** included in the executable MVP schema.

The diagram shows major columns only. **Use `schema.sql` for complete columns, constraints, indexes, and triggers.** Mermaid cardinality does not represent filtered indexes or transactional business rules.
