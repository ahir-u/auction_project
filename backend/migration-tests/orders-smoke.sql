BEGIN;

DO $$
DECLARE
    backfilled orders%ROWTYPE;
    payment_id bigint;
    order_record record;
BEGIN
    SELECT * INTO STRICT backfilled FROM orders;
    IF backfilled.status <> 'awaiting_payment' OR backfilled.paid_at IS NOT NULL OR backfilled.amount_cents <> 1200
        OR EXISTS (SELECT 1 FROM payments)
        OR NOT EXISTS (
            SELECT 1 FROM auction_results r JOIN auctions a ON a.id = r.auction_id
            JOIN bids b ON b.auction_id = r.auction_id AND b.id = r.winning_bid_id
            JOIN listings l ON l.id = a.listing_id
            WHERE r.auction_id = backfilled.auction_id AND r.outcome = 'winner_selected'
                AND b.bidder_id = backfilled.buyer_id AND b.amount_cents = backfilled.amount_cents
                AND l.storefront_id = backfilled.storefront_id AND l.sale_state = 'reserved'
                AND r.resolved_at = backfilled.created_at AND backfilled.updated_at = backfilled.created_at
        ) THEN
        RAISE EXCEPTION 'legacy winner backfill disagrees with the historical result';
    END IF;

    BEGIN
        UPDATE orders SET amount_cents = 1 WHERE id = backfilled.id;
        RAISE EXCEPTION 'order amount update unexpectedly succeeded' USING ERRCODE = 'P0002';
    EXCEPTION WHEN raise_exception THEN NULL;
    END;

    BEGIN
        UPDATE orders SET status = 'paid' WHERE id = backfilled.id;
        RAISE EXCEPTION 'paid order accepted without a payment timestamp';
    EXCEPTION WHEN check_violation THEN NULL;
    END;

    FOR order_record IN SELECT * FROM orders LOOP
        INSERT INTO payments (order_id, provider, merchant_id, create_request_id, capture_request_id,
            create_retry_until, retry_after, amount_cents, currency_code, status, created_at, updated_at)
        VALUES (order_record.id, 'paypal', 'TESTMERCHANT1', gen_random_uuid(), gen_random_uuid(),
            now() + interval '5 hours', now(), order_record.amount_cents, order_record.currency_code, 'creating', now(), now())
        RETURNING id INTO payment_id;

        BEGIN
            INSERT INTO payments (order_id, provider, merchant_id, create_request_id, capture_request_id,
                create_retry_until, retry_after, amount_cents, currency_code, status, created_at, updated_at)
            VALUES (order_record.id, 'paypal', 'TESTMERCHANT1', gen_random_uuid(), gen_random_uuid(),
                now() + interval '5 hours', now(), order_record.amount_cents, order_record.currency_code, 'creating', now(), now());
            RAISE EXCEPTION 'multiple unresolved payments accepted';
        EXCEPTION WHEN unique_violation THEN NULL;
        END;

        BEGIN
            UPDATE payments SET status = 'approval_required' WHERE id = payment_id;
            RAISE EXCEPTION 'checkout accepted without provider order ID';
        EXCEPTION WHEN check_violation THEN NULL;
        END;

        BEGIN
            DELETE FROM payments WHERE id = payment_id;
            RAISE EXCEPTION 'payment deletion unexpectedly succeeded' USING ERRCODE = 'P0002';
        EXCEPTION WHEN raise_exception THEN NULL;
        END;
    END LOOP;
END;
$$;

ROLLBACK;
