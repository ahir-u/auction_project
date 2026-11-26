BEGIN;

CREATE TABLE users (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    email TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    first_name TEXT NOT NULL,
    last_name TEXT NOT NULL,
    phone TEXT,
    avatar_key TEXT,
    account_type TEXT NOT NULL CHECK (account_type IN ('buyer', 'seller', 'admin')),
    status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'suspended')),
    email_verified_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT users_email_format_ck CHECK (email = btrim(email) AND length(email) BETWEEN 3 AND 320),
    CONSTRAINT users_password_hash_nonblank_ck CHECK (length(password_hash) > 0),
    CONSTRAINT users_name_nonblank_ck CHECK (length(btrim(first_name)) > 0 AND length(btrim(last_name)) > 0),
    CONSTRAINT users_id_account_type_uq UNIQUE (id, account_type)
);

CREATE UNIQUE INDEX users_email_case_insensitive_uq ON users (lower(email));

CREATE TABLE buyer_profiles (
    user_id BIGINT PRIMARY KEY,
    account_type TEXT NOT NULL DEFAULT 'buyer' CHECK (account_type = 'buyer'),
    nickname TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT buyer_profiles_user_type_fk
        FOREIGN KEY (user_id, account_type) REFERENCES users (id, account_type)
        ON UPDATE RESTRICT ON DELETE RESTRICT,
    CONSTRAINT buyer_profiles_nickname_ck
        CHECK (nickname IS NULL OR (nickname = btrim(nickname) AND length(nickname) BETWEEN 2 AND 40))
);

CREATE UNIQUE INDEX buyer_profiles_nickname_case_insensitive_uq
    ON buyer_profiles (lower(nickname)) WHERE nickname IS NOT NULL;

CREATE TABLE storefronts (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name TEXT NOT NULL CHECK (length(btrim(name)) BETWEEN 2 AND 120),
    description TEXT,
    city TEXT,
    address TEXT,
    instagram_url TEXT,
    picture_key TEXT,
    status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'suspended')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE seller_profiles (
    user_id BIGINT PRIMARY KEY,
    account_type TEXT NOT NULL DEFAULT 'seller' CHECK (account_type = 'seller'),
    storefront_id BIGINT NOT NULL REFERENCES storefronts (id) ON DELETE RESTRICT,
    role TEXT NOT NULL CHECK (role IN ('owner', 'employee')),
    membership_status TEXT NOT NULL DEFAULT 'active'
        CHECK (membership_status IN ('active', 'disabled')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT seller_profiles_user_type_fk
        FOREIGN KEY (user_id, account_type) REFERENCES users (id, account_type)
        ON UPDATE RESTRICT ON DELETE RESTRICT,
    CONSTRAINT seller_profiles_user_storefront_uq UNIQUE (user_id, storefront_id)
);

CREATE UNIQUE INDEX seller_profiles_one_owner_per_storefront_uq
    ON seller_profiles (storefront_id) WHERE role = 'owner' AND membership_status = 'active';

CREATE INDEX seller_profiles_storefront_idx
    ON seller_profiles (storefront_id, membership_status);

CREATE TABLE categories (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name TEXT NOT NULL CHECK (length(btrim(name)) BETWEEN 2 AND 100),
    slug TEXT NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$'),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE listings (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    storefront_id BIGINT NOT NULL REFERENCES storefronts (id) ON DELETE RESTRICT,
    created_by_seller_id BIGINT NOT NULL,
    category_id BIGINT NOT NULL REFERENCES categories (id) ON DELETE RESTRICT,
    title TEXT NOT NULL CHECK (length(btrim(title)) BETWEEN 3 AND 200),
    description TEXT NOT NULL CHECK (length(btrim(description)) > 0),
    item_condition TEXT NOT NULL
        CHECK (item_condition IN ('new', 'like_new', 'good', 'fair', 'poor')),
    is_bundle BOOLEAN NOT NULL DEFAULT FALSE,
    city TEXT,
    sale_state TEXT NOT NULL DEFAULT 'available'
        CHECK (sale_state IN ('available', 'reserved', 'sold')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT listings_creator_in_storefront_fk
        FOREIGN KEY (created_by_seller_id, storefront_id)
        REFERENCES seller_profiles (user_id, storefront_id)
        ON UPDATE RESTRICT ON DELETE RESTRICT
);

CREATE INDEX listings_storefront_created_idx ON listings (storefront_id, created_at DESC);
CREATE INDEX listings_category_created_idx ON listings (category_id, created_at DESC);
CREATE INDEX listings_sale_state_idx ON listings (sale_state);

CREATE TABLE listing_images (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    listing_id BIGINT NOT NULL REFERENCES listings (id) ON DELETE RESTRICT,
    storage_key TEXT NOT NULL CHECK (length(btrim(storage_key)) > 0),
    display_order INTEGER NOT NULL CHECK (display_order >= 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT listing_images_order_uq UNIQUE (listing_id, display_order) DEFERRABLE INITIALLY DEFERRED,
    CONSTRAINT listing_images_storage_key_uq UNIQUE (listing_id, storage_key)
);

CREATE TABLE favorites (
    buyer_id BIGINT NOT NULL REFERENCES buyer_profiles (user_id) ON DELETE RESTRICT,
    listing_id BIGINT NOT NULL REFERENCES listings (id) ON DELETE RESTRICT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (buyer_id, listing_id)
);

CREATE INDEX favorites_listing_idx ON favorites (listing_id);

CREATE TABLE auctions (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    listing_id BIGINT NOT NULL REFERENCES listings (id) ON DELETE RESTRICT,
    format TEXT NOT NULL DEFAULT 'english'
        CHECK (format IN ('english', 'dutch', 'sealed_first_price', 'vickrey')),
    status TEXT NOT NULL DEFAULT 'draft'
        CHECK (status IN ('draft', 'active', 'ended', 'cancelled')),
    currency_code VARCHAR(3) NOT NULL DEFAULT 'USD' CHECK (currency_code = 'USD'),
    starting_price_cents BIGINT NOT NULL CHECK (starting_price_cents > 0),
    minimum_increment_cents BIGINT,
    duration_seconds INTEGER NOT NULL
        CHECK (duration_seconds BETWEEN 3600 AND 2592000),
    starts_at TIMESTAMPTZ,
    ends_at TIMESTAMPTZ,
    closed_at TIMESTAMPTZ,
    current_highest_bid_id BIGINT,
    listing_snapshot JSONB,
    cancellation_reason TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT auctions_english_increment_ck CHECK (
        (format = 'english' AND minimum_increment_cents IS NOT NULL AND minimum_increment_cents > 0)
        OR (format <> 'english' AND minimum_increment_cents IS NULL)
    ),
    CONSTRAINT auctions_highest_bid_english_only_ck CHECK (
        current_highest_bid_id IS NULL OR format = 'english'
    ),
    CONSTRAINT auctions_duration_matches_deadline_ck CHECK (
        (starts_at IS NULL AND ends_at IS NULL)
        OR (starts_at IS NOT NULL AND ends_at = starts_at + make_interval(secs => duration_seconds))
    ),
    CONSTRAINT auctions_snapshot_shape_ck CHECK (
        listing_snapshot IS NULL OR (
            jsonb_typeof(listing_snapshot) = 'object'
            AND COALESCE(listing_snapshot ->> 'version' = '1', FALSE)
        )
    ),
    CONSTRAINT auctions_lifecycle_columns_ck CHECK (
        (status = 'draft' AND starts_at IS NULL AND ends_at IS NULL
            AND closed_at IS NULL AND listing_snapshot IS NULL
            AND current_highest_bid_id IS NULL)
        OR (status = 'active' AND starts_at IS NOT NULL AND ends_at IS NOT NULL
            AND closed_at IS NULL AND listing_snapshot IS NOT NULL)
        OR (status = 'ended' AND starts_at IS NOT NULL AND ends_at IS NOT NULL
            AND closed_at IS NOT NULL AND listing_snapshot IS NOT NULL)
        OR (status = 'cancelled' AND closed_at IS NOT NULL
            AND current_highest_bid_id IS NULL
            AND (
                (starts_at IS NULL AND ends_at IS NULL AND listing_snapshot IS NULL)
                OR (starts_at IS NOT NULL AND ends_at IS NOT NULL AND listing_snapshot IS NOT NULL)
            ))
    ),
    CONSTRAINT auctions_closed_after_start_ck CHECK (
        closed_at IS NULL OR starts_at IS NULL OR closed_at >= starts_at
    ),
    CONSTRAINT auctions_english_closed_after_deadline_ck CHECK (
        format <> 'english' OR status <> 'ended' OR closed_at >= ends_at
    )
);

CREATE UNIQUE INDEX auctions_one_active_per_listing_uq
    ON auctions (listing_id) WHERE status = 'active';

CREATE INDEX auctions_active_deadline_idx
    ON auctions (ends_at, id) WHERE status = 'active';

CREATE INDEX auctions_listing_created_idx ON auctions (listing_id, created_at DESC);

CREATE TABLE bids (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    auction_id BIGINT NOT NULL REFERENCES auctions (id) ON DELETE RESTRICT,
    bidder_id BIGINT NOT NULL REFERENCES buyer_profiles (user_id) ON DELETE RESTRICT,
    amount_cents BIGINT NOT NULL CHECK (amount_cents > 0),
    idempotency_key TEXT NOT NULL
        CHECK (length(idempotency_key) BETWEEN 8 AND 128),
    accepted_at TIMESTAMPTZ NOT NULL,
    CONSTRAINT bids_auction_id_uq UNIQUE (auction_id, id),
    CONSTRAINT bids_idempotency_uq UNIQUE (auction_id, bidder_id, idempotency_key)
);

CREATE INDEX bids_auction_price_order_idx
    ON bids (auction_id, amount_cents DESC, accepted_at ASC, id ASC);

CREATE INDEX bids_bidder_recent_idx ON bids (bidder_id, accepted_at DESC);

ALTER TABLE auctions
    ADD CONSTRAINT auctions_current_highest_bid_same_auction_fk
    FOREIGN KEY (id, current_highest_bid_id)
    REFERENCES bids (auction_id, id)
    ON UPDATE RESTRICT ON DELETE RESTRICT;

CREATE TABLE auction_results (
    auction_id BIGINT PRIMARY KEY REFERENCES auctions (id) ON DELETE RESTRICT,
    outcome TEXT NOT NULL CHECK (outcome IN ('winner_selected', 'unsold')),
    winning_bid_id BIGINT,
    final_price_cents BIGINT,
    resolved_at TIMESTAMPTZ NOT NULL,
    CONSTRAINT auction_results_winner_fields_ck CHECK (
        (outcome = 'winner_selected' AND winning_bid_id IS NOT NULL
            AND final_price_cents IS NOT NULL AND final_price_cents > 0)
        OR (outcome = 'unsold' AND winning_bid_id IS NULL AND final_price_cents IS NULL)
    ),
    CONSTRAINT auction_results_winner_same_auction_fk
        FOREIGN KEY (auction_id, winning_bid_id)
        REFERENCES bids (auction_id, id)
        ON UPDATE RESTRICT ON DELETE RESTRICT
);

CREATE TABLE auction_events (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    auction_id BIGINT NOT NULL REFERENCES auctions (id) ON DELETE RESTRICT,
    actor_user_id BIGINT REFERENCES users (id) ON DELETE RESTRICT,
    event_type TEXT NOT NULL CHECK (length(btrim(event_type)) > 0),
    details JSONB NOT NULL DEFAULT '{}'::JSONB
        CHECK (jsonb_typeof(details) = 'object'),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX auction_events_auction_time_idx
    ON auction_events (auction_id, created_at, id);

CREATE TABLE notifications (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users (id) ON DELETE RESTRICT,
    event_type TEXT NOT NULL CHECK (length(btrim(event_type)) > 0),
    payload JSONB NOT NULL DEFAULT '{}'::JSONB
        CHECK (jsonb_typeof(payload) = 'object'),
    read_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT notifications_read_after_create_ck
        CHECK (read_at IS NULL OR read_at >= created_at)
);

CREATE INDEX notifications_user_recent_idx
    ON notifications (user_id, created_at DESC);

CREATE INDEX notifications_user_unread_idx
    ON notifications (user_id, created_at DESC) WHERE read_at IS NULL;

CREATE FUNCTION prevent_immutable_record_mutation()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    RAISE EXCEPTION '% is append-only and cannot be updated or deleted', TG_TABLE_NAME;
END;
$$;

CREATE TRIGGER bids_append_only_trg
    BEFORE UPDATE OR DELETE ON bids
    FOR EACH ROW EXECUTE FUNCTION prevent_immutable_record_mutation();

CREATE TRIGGER auction_results_immutable_trg
    BEFORE UPDATE OR DELETE ON auction_results
    FOR EACH ROW EXECUTE FUNCTION prevent_immutable_record_mutation();

CREATE TRIGGER auction_events_append_only_trg
    BEFORE UPDATE OR DELETE ON auction_events
    FOR EACH ROW EXECUTE FUNCTION prevent_immutable_record_mutation();

CREATE FUNCTION validate_auction_update()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    IF OLD.status IN ('ended', 'cancelled') THEN
        RAISE EXCEPTION 'terminal auctions cannot be modified';
    END IF;

    IF OLD.status = 'draft' AND NEW.status NOT IN ('draft', 'active', 'cancelled') THEN
        RAISE EXCEPTION 'invalid auction transition: % -> %', OLD.status, NEW.status;
    END IF;

    IF OLD.status = 'active' AND NEW.status NOT IN ('active', 'ended', 'cancelled') THEN
        RAISE EXCEPTION 'invalid auction transition: % -> %', OLD.status, NEW.status;
    END IF;

    IF OLD.starts_at IS NOT NULL AND (
        NEW.listing_id IS DISTINCT FROM OLD.listing_id
        OR NEW.format IS DISTINCT FROM OLD.format
        OR NEW.currency_code IS DISTINCT FROM OLD.currency_code
        OR NEW.starting_price_cents IS DISTINCT FROM OLD.starting_price_cents
        OR NEW.minimum_increment_cents IS DISTINCT FROM OLD.minimum_increment_cents
        OR NEW.duration_seconds IS DISTINCT FROM OLD.duration_seconds
        OR NEW.starts_at IS DISTINCT FROM OLD.starts_at
        OR NEW.ends_at IS DISTINCT FROM OLD.ends_at
        OR NEW.listing_snapshot IS DISTINCT FROM OLD.listing_snapshot
    ) THEN
        RAISE EXCEPTION 'published auction terms and listing snapshot are immutable';
    END IF;

    IF OLD.status = 'active' AND NEW.status = 'cancelled'
        AND EXISTS (SELECT 1 FROM bids WHERE auction_id = OLD.id) THEN
        RAISE EXCEPTION 'cannot cancel an auction after a bid has been accepted';
    END IF;

    RETURN NEW;
END;
$$;

CREATE TRIGGER auctions_update_guard_trg
    BEFORE UPDATE ON auctions
    FOR EACH ROW EXECUTE FUNCTION validate_auction_update();

CREATE FUNCTION prevent_non_draft_auction_deletion()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    IF OLD.status <> 'draft' THEN
        RAISE EXCEPTION 'only draft auctions can be deleted';
    END IF;

    RETURN OLD;
END;
$$;

CREATE TRIGGER auctions_delete_guard_trg
    BEFORE DELETE ON auctions
    FOR EACH ROW EXECUTE FUNCTION prevent_non_draft_auction_deletion();

COMMIT;

-- v0.5 adds the authentication session table through migration 000002.
BEGIN;

CREATE TABLE sessions (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    token_hash BYTEA NOT NULL UNIQUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ NOT NULL,
    CONSTRAINT sessions_token_hash_length_ck CHECK (octet_length(token_hash) = 32),
    CONSTRAINT sessions_expiration_ck CHECK (
        isfinite(created_at) AND isfinite(expires_at) AND expires_at > created_at
    )
);

CREATE INDEX sessions_user_id_idx ON sessions (user_id);
CREATE INDEX sessions_expires_at_idx ON sessions (expires_at, id);

COMMIT;

-- v0.6 adds email verification tokens through migration 000003.
BEGIN;

CREATE TABLE email_verification_tokens (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id BIGINT NOT NULL UNIQUE REFERENCES users (id) ON DELETE CASCADE,
    email TEXT NOT NULL,
    token_hash BYTEA NOT NULL UNIQUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ NOT NULL,
    CONSTRAINT email_verification_tokens_email_ck CHECK (email = btrim(email) AND length(email) BETWEEN 3 AND 320),
    CONSTRAINT email_verification_tokens_hash_length_ck CHECK (octet_length(token_hash) = 32),
    CONSTRAINT email_verification_tokens_expiration_ck CHECK (
        isfinite(created_at) AND isfinite(expires_at) AND expires_at > created_at
    )
);

CREATE INDEX email_verification_tokens_expires_at_idx ON email_verification_tokens (expires_at, id);

COMMIT;
