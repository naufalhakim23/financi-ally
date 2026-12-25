ALTER TABLE oauth_identities DROP CONSTRAINT oauth_identities_provider_check;
ALTER TABLE oauth_identities ADD CONSTRAINT oauth_identities_provider_check
    CHECK (provider IN ('google', 'apple'));
ALTER TABLE password_resets DROP COLUMN purpose;
ALTER TABLE users DROP COLUMN email_verified_at;
