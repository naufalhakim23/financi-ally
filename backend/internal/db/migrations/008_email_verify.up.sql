-- Open sign-up needs proof the address belongs to whoever registered it.
-- Rows that exist now predate launch (v2 was never deployed), so they count as verified.
ALTER TABLE users ADD COLUMN email_verified_at timestamptz;
UPDATE users SET email_verified_at = created_at;

-- Verification codes reuse the reset-code table: same TTL, attempt ceiling,
-- throttle and hashing. purpose keeps a reset code from verifying an email and back.
ALTER TABLE password_resets
    ADD COLUMN purpose text NOT NULL DEFAULT 'reset' CHECK (purpose IN ('reset', 'verify'));

-- Sign-in with GitHub and Microsoft alongside Google (auth/oauth.go).
ALTER TABLE oauth_identities DROP CONSTRAINT oauth_identities_provider_check;
ALTER TABLE oauth_identities ADD CONSTRAINT oauth_identities_provider_check
    CHECK (provider IN ('google', 'apple', 'github', 'microsoft'));
