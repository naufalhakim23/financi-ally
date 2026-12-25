# 0020: social sign-in (Google, GitHub, Microsoft)

v1's `/auth/google` redeemed a code the mobile app produced. v2 has no mobile
app, so it is replaced by a server-side redirect flow for any provider:
`/auth/oauth/{id}/start` → provider → `/auth/oauth/{id}/callback` → refresh
cookie → `/app`. A state cookie bound to the provider stops login CSRF.
`GET /auth/providers` tells the web which buttons to draw; a provider with no
client id/secret is simply off.

- **Offered:** Google, GitHub (primary email must be verified, read from
  `/user/emails`), Microsoft personal accounts only (`consumers` tenant).
- **Why not work/school Microsoft:** an Entra admin can set any email without
  proving it ("nOAuth"), and accounts are linked by email.
- **Not offered:** Apple (paid developer program, `form_post` callback, private
  relay emails) and Facebook (no verified-email flag). Add when someone asks.
- Linking by email keeps one account per address across providers; the
  squatted-account rule from 0019 applies to all of them.
