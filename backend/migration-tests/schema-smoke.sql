BEGIN;

DO $$
DECLARE
    table_count integer;
BEGIN
    SELECT count(*) INTO table_count
    FROM information_schema.tables
    WHERE table_schema = 'public' AND table_type = 'BASE TABLE'
        AND table_name <> 'schema_migrations';

    IF table_count <> 13 THEN
        RAISE EXCEPTION 'expected 13 domain tables, found %', table_count;
    END IF;
    RAISE NOTICE 'Found all 13 domain tables';
END;
$$;

CREATE FUNCTION pg_temp.expect_error(statement text, expected_state text, expected_detail text)
RETURNS void
LANGUAGE plpgsql
AS $$
DECLARE
    actual_detail text;
BEGIN
    EXECUTE statement;
    RAISE EXCEPTION 'expected % (%), but statement succeeded: %', expected_state, expected_detail, statement;
EXCEPTION WHEN OTHERS THEN
    IF SQLSTATE = 'P0001' THEN
        actual_detail := SQLERRM;
    ELSE
        GET STACKED DIAGNOSTICS actual_detail = CONSTRAINT_NAME;
    END IF;

    IF SQLSTATE <> expected_state OR actual_detail IS DISTINCT FROM expected_detail THEN
        RAISE;
    END IF;
    RAISE NOTICE 'Rejected as expected: % (%)', expected_detail, expected_state;
END;
$$;

DO $$
DECLARE
    buyer bigint;
    owner_id bigint;
    replacement_id bigint;
    shop bigint;
    other_shop bigint;
    category bigint;
    listing bigint;
    other_listing bigint;
    auction bigint;
    other_auction bigint;
    unused_draft bigint;
    bid bigint;
    other_bid bigint;
    history_table text;
    published_at constant timestamptz := '2026-11-23 00:00:00+00';
    deadline constant timestamptz := published_at + interval '1 hour';
    snapshot constant jsonb := '{"version": 1, "title": "Demo game"}';
BEGIN
    INSERT INTO users (email, password_hash, first_name, last_name, account_type)
    VALUES ('buyer@example.test', 'smoke-test-only', 'Test', 'Buyer', 'buyer')
    RETURNING id INTO buyer;
    INSERT INTO users (email, password_hash, first_name, last_name, account_type)
    VALUES ('owner@example.test', 'smoke-test-only', 'Test', 'Owner', 'seller')
    RETURNING id INTO owner_id;
    INSERT INTO users (email, password_hash, first_name, last_name, account_type)
    VALUES ('replacement@example.test', 'smoke-test-only', 'Test', 'Replacement', 'seller')
    RETURNING id INTO replacement_id;

    INSERT INTO storefronts (name) VALUES ('Test shop') RETURNING id INTO shop;
    INSERT INTO storefronts (name) VALUES ('Other shop') RETURNING id INTO other_shop;

    PERFORM pg_temp.expect_error(
        format('INSERT INTO buyer_profiles (user_id) VALUES (%s)', owner_id),
        '23503', 'buyer_profiles_user_type_fk');
    PERFORM pg_temp.expect_error(
        format('INSERT INTO seller_profiles (user_id, storefront_id, role) VALUES (%s, %s, %L)',
            buyer, shop, 'owner'),
        '23503', 'seller_profiles_user_type_fk');
    INSERT INTO buyer_profiles (user_id, nickname) VALUES (buyer, 'Test bidder');
    INSERT INTO seller_profiles (user_id, storefront_id, role) VALUES (owner_id, shop, 'owner');

    PERFORM pg_temp.expect_error(
        format('INSERT INTO seller_profiles (user_id, storefront_id, role) VALUES (%s, %s, %L)',
            replacement_id, shop, 'owner'),
        '23505', 'seller_profiles_one_owner_per_storefront_uq');
    UPDATE seller_profiles SET membership_status = 'disabled' WHERE user_id = owner_id;
    INSERT INTO seller_profiles (user_id, storefront_id, role) VALUES (replacement_id, shop, 'owner');
    PERFORM pg_temp.expect_error(
        format('UPDATE seller_profiles SET membership_status = %L WHERE user_id = %s', 'active', owner_id),
        '23505', 'seller_profiles_one_owner_per_storefront_uq');
    RAISE NOTICE 'Replaced a disabled owner and retained the former membership';

    INSERT INTO categories (name, slug) VALUES ('Board games', 'board-games') RETURNING id INTO category;
    PERFORM pg_temp.expect_error(format($sql$
        INSERT INTO listings (storefront_id, created_by_seller_id, category_id, title, description, item_condition)
        VALUES (%s, %s, %s, 'Demo game', 'Demo description', 'good')
        $sql$, other_shop, replacement_id, category),
        '23503', 'listings_creator_in_storefront_fk');
    INSERT INTO listings (storefront_id, created_by_seller_id, category_id, title, description, item_condition)
    VALUES (shop, replacement_id, category, 'Demo game', 'Demo description', 'good')
    RETURNING id INTO listing;
    INSERT INTO listings (storefront_id, created_by_seller_id, category_id, title, description, item_condition)
    VALUES (shop, replacement_id, category, 'Another game', 'Another description', 'good')
    RETURNING id INTO other_listing;

    INSERT INTO listing_images (listing_id, storage_key, display_order)
    VALUES (listing, 'smoke/front', 0), (listing, 'smoke/back', 1);
    UPDATE listing_images SET display_order = 1 WHERE listing_id = listing AND storage_key = 'smoke/front';
    UPDATE listing_images SET display_order = 0 WHERE listing_id = listing AND storage_key = 'smoke/back';
    INSERT INTO favorites (buyer_id, listing_id) VALUES (buyer, listing);

    PERFORM pg_temp.expect_error(format($sql$
        INSERT INTO auctions (listing_id, status, starting_price_cents, minimum_increment_cents, duration_seconds)
        VALUES (%s, 'invalid', 1000, 100, 3600)
        $sql$, listing),
        '23514', 'auctions_lifecycle_columns_ck');
    INSERT INTO auctions (listing_id, starting_price_cents, minimum_increment_cents, duration_seconds)
    VALUES (listing, 1000, 100, 3600) RETURNING id INTO auction;
    INSERT INTO auctions (listing_id, starting_price_cents, minimum_increment_cents, duration_seconds)
    VALUES (other_listing, 1000, 100, 3600) RETURNING id INTO other_auction;
    INSERT INTO auctions (listing_id, starting_price_cents, minimum_increment_cents, duration_seconds)
    VALUES (listing, 1000, 100, 3600) RETURNING id INTO unused_draft;

    PERFORM pg_temp.expect_error(format($sql$
        UPDATE auctions SET status = 'active', starts_at = %L, ends_at = %L, listing_snapshot = %L
        WHERE id = %s
        $sql$, published_at, deadline + interval '1 second', snapshot, auction),
        '23514', 'auctions_duration_matches_deadline_ck');
    UPDATE auctions SET status = 'active', starts_at = published_at, ends_at = deadline, listing_snapshot = snapshot
    WHERE id IN (auction, other_auction);
    PERFORM pg_temp.expect_error(format($sql$
        UPDATE auctions SET status = 'active', starts_at = %L, ends_at = %L, listing_snapshot = %L
        WHERE id = %s
        $sql$, published_at, deadline, snapshot, unused_draft),
        '23505', 'auctions_one_active_per_listing_uq');
    DELETE FROM auctions WHERE id = unused_draft;
    PERFORM pg_temp.expect_error(
        format('DELETE FROM auctions WHERE id = %s', other_auction),
        'P0001', 'only draft auctions can be deleted');
    PERFORM pg_temp.expect_error(
        format('UPDATE auctions SET starting_price_cents = 1200 WHERE id = %s', auction),
        'P0001', 'published auction terms and listing snapshot are immutable');
    PERFORM pg_temp.expect_error(
        format('UPDATE auctions SET status = %L, closed_at = %L WHERE id = %s',
            'ended', deadline - interval '1 second', auction),
        '23514', 'auctions_english_closed_after_deadline_ck');

    PERFORM pg_temp.expect_error(format($sql$
        INSERT INTO bids (auction_id, bidder_id, amount_cents, idempotency_key, accepted_at)
        VALUES (%s, %s, 0, 'invalid-amount', %L)
        $sql$, auction, buyer, published_at),
        '23514', 'bids_amount_cents_check');
    INSERT INTO bids (auction_id, bidder_id, amount_cents, idempotency_key, accepted_at)
    VALUES (auction, buyer, 1200, 'bid-request', published_at + interval '1 minute')
    RETURNING id INTO bid;
    INSERT INTO bids (auction_id, bidder_id, amount_cents, idempotency_key, accepted_at)
    VALUES (other_auction, buyer, 1000, 'bid-request', published_at + interval '1 minute')
    RETURNING id INTO other_bid;
    PERFORM pg_temp.expect_error(format($sql$
        INSERT INTO bids (auction_id, bidder_id, amount_cents, idempotency_key, accepted_at)
        VALUES (%s, %s, 1300, 'bid-request', %L)
        $sql$, auction, buyer, published_at + interval '2 minutes'),
        '23505', 'bids_idempotency_uq');
    PERFORM pg_temp.expect_error(
        format('UPDATE auctions SET current_highest_bid_id = %s WHERE id = %s', other_bid, auction),
        '23503', 'auctions_current_highest_bid_same_auction_fk');
    UPDATE auctions SET current_highest_bid_id = bid WHERE id = auction;
    PERFORM pg_temp.expect_error(format($sql$
        UPDATE auctions SET status = 'cancelled', current_highest_bid_id = NULL, closed_at = %L
        WHERE id = %s
        $sql$, published_at + interval '2 minutes', auction),
        'P0001', 'cannot cancel an auction after a bid has been accepted');
    PERFORM pg_temp.expect_error(format($sql$
        INSERT INTO auction_results (auction_id, outcome, winning_bid_id, final_price_cents, resolved_at)
        VALUES (%s, 'winner_selected', %s, 1200, %L)
        $sql$, auction, other_bid, deadline),
        '23503', 'auction_results_winner_same_auction_fk');
    INSERT INTO auction_results (auction_id, outcome, winning_bid_id, final_price_cents, resolved_at)
    VALUES (auction, 'winner_selected', bid, 1200, deadline);
    UPDATE auctions SET status = 'ended', closed_at = deadline WHERE id = auction;
    UPDATE listings SET sale_state = 'reserved' WHERE id = listing;
    INSERT INTO auction_events (auction_id, event_type) VALUES (auction, 'auction_ended');
    INSERT INTO notifications (user_id, event_type) VALUES (buyer, 'auction_ended');
    PERFORM pg_temp.expect_error(
        format('UPDATE auctions SET updated_at = now() WHERE id = %s', auction),
        'P0001', 'terminal auctions cannot be modified');

    FOREACH history_table IN ARRAY ARRAY['bids', 'auction_results', 'auction_events'] LOOP
        PERFORM pg_temp.expect_error(
            format('UPDATE %I SET auction_id = auction_id', history_table),
            'P0001', history_table || ' is append-only and cannot be updated or deleted');
        PERFORM pg_temp.expect_error(
            format('DELETE FROM %I', history_table),
            'P0001', history_table || ' is append-only and cannot be updated or deleted');
    END LOOP;
END;
$$;

COMMIT;

DO $$
BEGIN
    IF (SELECT count(*) FROM listing_images WHERE (storage_key, display_order)
        IN (('smoke/front', 1), ('smoke/back', 0))) <> 2 THEN
        RAISE EXCEPTION 'image order swap was not committed';
    END IF;
    RAISE NOTICE 'Committed image order swap and representative auction lifecycle';
END;
$$;
