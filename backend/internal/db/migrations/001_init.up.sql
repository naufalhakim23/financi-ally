-- v2 baseline: auth (users, refresh tokens, oauth, password resets) + fx_rates.
-- v1's 10 migrations are squashed; v2 starts on an empty database.

CREATE TABLE users (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    email        text        NOT NULL UNIQUE,
    password_hash text,              -- NULL for OAuth-only users (no password set)
    base_currency char(3)     NOT NULL DEFAULT 'IDR',
    created_at   timestamptz NOT NULL DEFAULT now()
);

-- Opaque refresh tokens are stored hashed (sha256); the raw token leaves the
-- server only at issue time. Rotate-on-use: a refresh revokes itself and mints
-- a replacement, so a stolen token is single-use.
CREATE TABLE refresh_tokens (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    uuid        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash bytea       NOT NULL UNIQUE,
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX refresh_tokens_user_id_idx ON refresh_tokens(user_id);

-- One user may have identities from multiple providers; provider+provider_uid
-- is globally unique per provider.
CREATE TABLE oauth_identities (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      uuid        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    provider     text        NOT NULL CHECK (provider IN ('google', 'apple')),
    provider_uid text        NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (provider, provider_uid)
);
CREATE INDEX oauth_identities_user_id_idx ON oauth_identities(user_id);

-- Password reset. A short numeric code is emailed and typed back into the app —
-- not a link — because the client is a native app and a link would need a
-- verified deep-link/universal-link setup on both platforms to be reliable.
--
-- Only the sha256 of the code is stored, same discipline as refresh_tokens: the
-- raw code exists in the email and nowhere else.
CREATE TABLE password_resets (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     uuid        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    code_hash   bytea       NOT NULL,
    expires_at  timestamptz NOT NULL,
    consumed_at timestamptz,
    -- Wrong guesses against a 6-digit code are cheap; the counter is what makes
    -- brute force expensive. Burned at a fixed ceiling, not rate-limited by IP.
    attempts    int         NOT NULL DEFAULT 0,
    created_at  timestamptz NOT NULL DEFAULT now()
);

-- Every lookup is "the live request for this user", so the index carries the
-- liveness predicate rather than filtering a full per-user scan.
CREATE INDEX password_resets_live_idx
    ON password_resets(user_id)
    WHERE consumed_at IS NULL;

CREATE TABLE fx_rates (
    base   char(3)  NOT NULL,
    quote  char(3)  NOT NULL,
    day    date     NOT NULL,
    rate   numeric  NOT NULL,
    source text     NOT NULL DEFAULT 'frankfurter',
    PRIMARY KEY (base, quote, day)
);
