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
