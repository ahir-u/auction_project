BEGIN;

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

DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM listings l
        WHERE l.sale_state = 'sold' OR (l.sale_state = 'reserved' AND (
            (SELECT count(*) FROM auctions a JOIN auction_results r ON r.auction_id = a.id
                WHERE a.listing_id = l.id AND r.outcome = 'winner_selected') <> 1
            OR EXISTS (SELECT 1 FROM auctions a WHERE a.listing_id = l.id AND a.status = 'active')
        ))
    ) OR EXISTS (
        SELECT 1 FROM auctions a LEFT JOIN auction_results r ON r.auction_id = a.id
        WHERE (a.status = 'ended' AND r.auction_id IS NULL)
            OR (a.status <> 'ended' AND r.auction_id IS NOT NULL)
    ) THEN
        RAISE EXCEPTION 'inconsistent listing or auction result history, review before migrating orders';
    END IF;
END;
$$;

INSERT INTO orders (auction_id, buyer_id, storefront_id, amount_cents, currency_code, created_at, updated_at)
SELECT r.auction_id, b.bidder_id, l.storefront_id, r.final_price_cents, a.currency_code, r.resolved_at, r.resolved_at
FROM auction_results r
JOIN auctions a ON a.id = r.auction_id
JOIN listings l ON l.id = a.listing_id
JOIN bids b ON b.auction_id = r.auction_id AND b.id = r.winning_bid_id
WHERE r.outcome = 'winner_selected'
ORDER BY r.resolved_at, r.auction_id;

COMMIT;
