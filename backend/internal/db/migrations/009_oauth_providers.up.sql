-- Sign-in with GitHub and Microsoft alongside Google (auth/oauth.go).
ALTER TABLE oauth_identities DROP CONSTRAINT oauth_identities_provider_check;
ALTER TABLE oauth_identities ADD CONSTRAINT oauth_identities_provider_check
    CHECK (provider IN ('google', 'apple', 'github', 'microsoft'));
