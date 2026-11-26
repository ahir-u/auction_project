BEGIN;

DO $$
DECLARE
    buyer bigint;
    owner_id bigint;
BEGIN
    IF (SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public'
        AND table_type = 'BASE TABLE' AND table_name <> 'schema_migrations') <> 15 THEN
        RAISE EXCEPTION 'expected 15 domain tables with verification tokens';
    END IF;
    SELECT id INTO STRICT buyer FROM users WHERE email = 'buyer@example.test';
    SELECT id INTO STRICT owner_id FROM users WHERE email = 'owner@example.test';
    INSERT INTO email_verification_tokens (user_id, email, token_hash, expires_at)
    VALUES (buyer, 'buyer@example.test', decode(repeat('ab', 32), 'hex'), now() + interval '24 hours');

    BEGIN
        INSERT INTO email_verification_tokens (user_id, email, token_hash, expires_at)
        VALUES (buyer, 'buyer@example.test', decode(repeat('cd', 32), 'hex'), now() + interval '24 hours');
        RAISE EXCEPTION 'multiple outstanding tokens for one user accepted';
    EXCEPTION WHEN unique_violation THEN
        NULL;
    END;

    BEGIN
        INSERT INTO email_verification_tokens (user_id, email, token_hash, expires_at)
        VALUES (owner_id, 'owner@example.test', decode(repeat('ab', 32), 'hex'), now() + interval '24 hours');
        RAISE EXCEPTION 'duplicate token digest accepted';
    EXCEPTION WHEN unique_violation THEN
        NULL;
    END;

    BEGIN
        INSERT INTO email_verification_tokens (user_id, email, token_hash, expires_at)
        VALUES (owner_id, 'owner@example.test', decode('ab', 'hex'), now() + interval '24 hours');
        RAISE EXCEPTION 'short digest accepted';
    EXCEPTION WHEN check_violation THEN
        NULL;
    END;

    BEGIN
        INSERT INTO email_verification_tokens (user_id, email, token_hash, expires_at)
        VALUES (owner_id, 'owner@example.test', decode(repeat('cd', 32), 'hex'), now());
        RAISE EXCEPTION 'token expiring at issuance accepted';
    EXCEPTION WHEN check_violation THEN
        NULL;
    END;

    BEGIN
        INSERT INTO email_verification_tokens (user_id, email, token_hash, expires_at)
        VALUES (0, 'missing@example.test', decode(repeat('cd', 32), 'hex'), now() + interval '24 hours');
        RAISE EXCEPTION 'token for a missing user accepted';
    EXCEPTION WHEN foreign_key_violation THEN
        NULL;
    END;
END;
$$;

COMMIT;
