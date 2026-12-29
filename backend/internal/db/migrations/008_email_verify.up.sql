-- Open sign-up needs proof the address belongs to whoever registered it.
-- Rows that exist now predate launch (v2 was never deployed), so they count as verified.
ALTER TABLE users ADD COLUMN email_verified_at timestamptz;
UPDATE users SET email_verified_at = created_at;

-- Verification codes reuse the reset-code table: same TTL, attempt ceiling,
-- throttle and hashing. purpose keeps a reset code from verifying an email and back.
ALTER TABLE password_resets
    ADD COLUMN purpose text NOT NULL DEFAULT 'reset' CHECK (purpose IN ('reset', 'verify'));
