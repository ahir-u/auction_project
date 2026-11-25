BEGIN;

DO $$
DECLARE
    buyer bigint;
BEGIN
    IF (SELECT count(*) FROM information_schema.tables
        WHERE table_schema = 'public' AND table_type = 'BASE TABLE'
            AND table_name <> 'schema_migrations') <> 14 THEN
        RAISE EXCEPTION 'expected 14 domain tables with sessions';
    END IF;

    SELECT id INTO STRICT buyer FROM users WHERE email = 'buyer@example.test';
    INSERT INTO sessions (user_id, token_hash, expires_at)
    VALUES (buyer, decode(repeat('ab', 32), 'hex'), now() + interval '24 hours'),
           (buyer, decode(repeat('cd', 32), 'hex'), now() + interval '24 hours');

    BEGIN
        INSERT INTO sessions (user_id, token_hash, expires_at)
        VALUES (buyer, decode(repeat('ab', 32), 'hex'), now() + interval '24 hours');
        RAISE EXCEPTION 'duplicate token hash accepted';
    EXCEPTION WHEN unique_violation THEN
        NULL;
    END;

    BEGIN
        INSERT INTO sessions (user_id, token_hash, expires_at)
        VALUES (buyer, decode('ab', 'hex'), now() + interval '24 hours');
        RAISE EXCEPTION 'short token hash accepted';
    EXCEPTION WHEN check_violation THEN
        NULL;
    END;

    BEGIN
        INSERT INTO sessions (user_id, token_hash, expires_at)
        VALUES (buyer, decode(repeat('ef', 32), 'hex'), now());
        RAISE EXCEPTION 'session that expires at creation accepted';
    EXCEPTION WHEN check_violation THEN
        NULL;
    END;

    BEGIN
        INSERT INTO sessions (user_id, token_hash, expires_at)
        VALUES (0, decode(repeat('ef', 32), 'hex'), now() + interval '24 hours');
        RAISE EXCEPTION 'session for a missing user accepted';
    EXCEPTION WHEN foreign_key_violation THEN
        NULL;
    END;
END;
$$;

COMMIT;
