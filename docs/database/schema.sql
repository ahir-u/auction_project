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

-- v0.7 adds orders and sandbox payment attempts through migration 000004.

CREATE TABLE orders (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    auction_id BIGINT NOT NULL UNIQUE REFERENCES auction_results (auction_id) ON DELETE RESTRICT,
    buyer_id BIGINT NOT NULL REFERENCES buyer_profiles (user_id) ON DELETE RESTRICT,
    storefront_id BIGINT NOT NULL REFERENCES storefronts (id) ON DELETE RESTRICT,
    amount_cents BIGINT NOT NULL CHECK (amount_cents BETWEEN 1 AND 9007199254740991),
    currency_code VARCHAR(3) NOT NULL CHECK (currency_code = 'USD'),
    status TEXT NOT NULL DEFAULT 'awaiting_payment',
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    paid_at TIMESTAMPTZ,
    CONSTRAINT orders_financial_terms_uq UNIQUE (id, amount_cents, currency_code),
    CONSTRAINT orders_lifecycle_ck CHECK (
        isfinite(created_at) AND isfinite(updated_at) AND updated_at >= created_at AND (
            (status = 'awaiting_payment' AND paid_at IS NULL)
            OR (status = 'paid' AND paid_at IS NOT NULL AND paid_at = updated_at)
        )
    )
);

CREATE INDEX orders_buyer_id_idx ON orders (buyer_id, id DESC);
CREATE INDEX orders_storefront_id_idx ON orders (storefront_id, id DESC);

CREATE TABLE payments (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    order_id BIGINT NOT NULL,
    provider TEXT NOT NULL CHECK (provider = 'paypal'),
    merchant_id TEXT NOT NULL CHECK (merchant_id ~ '^[A-Z0-9]{13}$'),
    provider_order_id TEXT CHECK (provider_order_id ~ '^[A-Z0-9]{1,36}$'),
    provider_capture_id TEXT CHECK (provider_capture_id ~ '^[A-Z0-9]{1,36}$'),
    approval_url TEXT CHECK (length(approval_url) BETWEEN 1 AND 2048),
    create_request_id UUID NOT NULL UNIQUE,
    capture_request_id UUID NOT NULL UNIQUE,
    create_retry_until TIMESTAMPTZ NOT NULL,
    capture_started_at TIMESTAMPTZ,
    capture_retry_until TIMESTAMPTZ,
    retry_after TIMESTAMPTZ NOT NULL,
    next_check_at TIMESTAMPTZ,
    check_count INTEGER NOT NULL DEFAULT 0 CHECK (check_count BETWEEN 0 AND 10),
    amount_cents BIGINT NOT NULL CHECK (amount_cents BETWEEN 1 AND 1000000),
    currency_code VARCHAR(3) NOT NULL CHECK (currency_code = 'USD'),
    status TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    completed_at TIMESTAMPTZ,
    CONSTRAINT payments_order_terms_fk FOREIGN KEY (order_id, amount_cents, currency_code)
        REFERENCES orders (id, amount_cents, currency_code) ON DELETE RESTRICT,
    CONSTRAINT payments_provider_order_uq UNIQUE (provider, provider_order_id),
    CONSTRAINT payments_provider_capture_uq UNIQUE (provider, provider_capture_id),
    CONSTRAINT payments_request_ids_ck CHECK (create_request_id <> capture_request_id),
    CONSTRAINT payments_time_ck CHECK (
        isfinite(created_at) AND isfinite(updated_at) AND updated_at >= created_at
        AND isfinite(create_retry_until) AND create_retry_until > created_at
        AND isfinite(retry_after) AND retry_after >= created_at
        AND (next_check_at IS NULL OR (isfinite(next_check_at) AND next_check_at >= created_at))
        AND ((capture_started_at IS NULL AND capture_retry_until IS NULL)
            OR (capture_started_at IS NOT NULL AND capture_started_at BETWEEN created_at AND updated_at
                AND (capture_retry_until IS NULL
                    OR (isfinite(capture_retry_until) AND capture_retry_until > capture_started_at))))
    ),
    CONSTRAINT payments_state_ck CHECK (
        ((status = 'creating' AND provider_order_id IS NULL AND approval_url IS NULL AND capture_started_at IS NULL)
        OR (status = 'approval_required' AND provider_order_id IS NOT NULL AND capture_started_at IS NULL)
        OR (status IN ('capture_uncertain', 'capture_pending', 'completed')
            AND provider_order_id IS NOT NULL AND capture_started_at IS NOT NULL)
        OR (status = 'failed' AND provider_order_id IS NOT NULL))
        AND ((status = 'completed' AND provider_capture_id IS NOT NULL AND completed_at IS NOT NULL
                AND completed_at = updated_at)
            OR (status <> 'completed' AND provider_capture_id IS NULL AND completed_at IS NULL))
        AND ((status IN ('capture_uncertain', 'capture_pending')) = (next_check_at IS NOT NULL))
    )
);

CREATE UNIQUE INDEX payments_one_unresolved_per_order_uq
    ON payments (order_id) WHERE status IN ('creating', 'approval_required', 'capture_uncertain', 'capture_pending');
CREATE UNIQUE INDEX payments_one_completed_per_order_uq ON payments (order_id) WHERE status = 'completed';
CREATE INDEX payments_order_history_idx ON payments (order_id, id DESC);
CREATE INDEX payments_reconciliation_idx ON payments (next_check_at, id)
    WHERE status IN ('capture_uncertain', 'capture_pending');

CREATE FUNCTION validate_order_write()
RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' THEN
        IF (NEW.id, NEW.auction_id, NEW.buyer_id, NEW.storefront_id, NEW.amount_cents, NEW.currency_code, NEW.created_at)
            IS DISTINCT FROM
            (OLD.id, OLD.auction_id, OLD.buyer_id, OLD.storefront_id, OLD.amount_cents, OLD.currency_code, OLD.created_at)
            OR OLD.status <> 'awaiting_payment' OR NEW.status <> 'paid' OR NEW.updated_at < OLD.updated_at THEN
            RAISE EXCEPTION 'invalid order update';
        END IF;
        RETURN NEW;
    END IF;

    IF NEW.status <> 'awaiting_payment' OR NOT EXISTS (
        SELECT 1 FROM auction_results r
        JOIN auctions a ON a.id = r.auction_id
        JOIN listings l ON l.id = a.listing_id
        JOIN bids b ON b.auction_id = r.auction_id AND b.id = r.winning_bid_id
        WHERE r.auction_id = NEW.auction_id AND r.outcome = 'winner_selected'
            AND a.status = 'ended' AND a.format = 'english' AND a.closed_at = r.resolved_at
            AND isfinite(r.resolved_at) AND l.sale_state = 'reserved' AND l.storefront_id = NEW.storefront_id
            AND jsonb_typeof(a.listing_snapshot->'title') = 'string'
            AND b.id = a.current_highest_bid_id AND b.bidder_id = NEW.buyer_id
            AND b.accepted_at >= a.starts_at AND b.accepted_at < a.ends_at
            AND b.amount_cents = r.final_price_cents AND r.final_price_cents = NEW.amount_cents
            AND a.currency_code = NEW.currency_code AND r.resolved_at = NEW.created_at
            AND b.id = (SELECT ledger.id FROM bids ledger WHERE ledger.auction_id = a.id
                ORDER BY ledger.amount_cents DESC, ledger.accepted_at, ledger.id LIMIT 1)
    ) THEN
        RAISE EXCEPTION 'order does not match a consistent reserved auction winner';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER orders_write_guard_trg BEFORE INSERT OR UPDATE ON orders
    FOR EACH ROW EXECUTE FUNCTION validate_order_write();
CREATE TRIGGER orders_delete_guard_trg BEFORE DELETE ON orders
    FOR EACH ROW EXECUTE FUNCTION prevent_immutable_record_mutation();

CREATE FUNCTION validate_payment_update()
RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    IF (NEW.id, NEW.order_id, NEW.provider, NEW.merchant_id, NEW.create_request_id, NEW.capture_request_id,
        NEW.create_retry_until, NEW.amount_cents, NEW.currency_code, NEW.created_at)
        IS DISTINCT FROM
        (OLD.id, OLD.order_id, OLD.provider, OLD.merchant_id, OLD.create_request_id, OLD.capture_request_id,
        OLD.create_retry_until, OLD.amount_cents, OLD.currency_code, OLD.created_at)
        OR (OLD.provider_order_id IS NOT NULL AND NEW.provider_order_id IS DISTINCT FROM OLD.provider_order_id)
        OR (OLD.capture_started_at IS NOT NULL AND NEW.capture_started_at IS DISTINCT FROM OLD.capture_started_at)
        OR (OLD.capture_retry_until IS NOT NULL AND NEW.capture_retry_until IS DISTINCT FROM OLD.capture_retry_until)
        OR NEW.updated_at < OLD.updated_at
        OR NOT (CASE OLD.status
            WHEN 'creating' THEN NEW.status IN ('creating', 'approval_required')
            WHEN 'approval_required' THEN NEW.status IN ('approval_required', 'capture_uncertain', 'failed')
            WHEN 'capture_uncertain' THEN NEW.status IN ('capture_uncertain', 'capture_pending', 'completed', 'failed')
            WHEN 'capture_pending' THEN NEW.status IN ('capture_pending', 'completed', 'failed')
            ELSE FALSE
        END)
    THEN
        RAISE EXCEPTION 'invalid payment update';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER payments_update_guard_trg BEFORE UPDATE ON payments
    FOR EACH ROW EXECUTE FUNCTION validate_payment_update();
CREATE TRIGGER payments_delete_guard_trg BEFORE DELETE ON payments
    FOR EACH ROW EXECUTE FUNCTION prevent_immutable_record_mutation();
