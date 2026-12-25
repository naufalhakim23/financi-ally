# 0017 — v2 reset (V0 scaffold)

Date: 2026-12-25. Plan: `agent-memory/plans/financi-ally/v2.md` (approved, agent-memory PR #1).

## The decision
Rebuild Financi-Ally as a net worth + portfolio tracker on branch `v2` in the same
repo. The owner confirmed v1 went wrong on: double-entry too heavy for daily
logging, offline sync too complex, books the wrong model, too many screens,
schema/contract drift (0016 drift 1).

## What V0 did
- Removed backend packages `ledger`, `sync`, `household`, `budget`, `recurring`,
  `reporting`, the `LedgerScope` middleware and `Principal.Ledger*` fields, the
  recurring scheduler and config, `scripts/entry_patterns.sql`.
- Squashed v1's 10 migrations into `001_init` (users, refresh_tokens,
  oauth_identities, password_resets, fx_rates). v2 starts on an empty database.
- Trimmed the contract to `/healthz`, `/auth/*`, `/fx/*`.
- Removed `mobile/` (frozen on `main`) and its CI job; trimmed
  `shared-context/domain` to `money`, `fx`, `validate`.
- Web: four screens (Overview, Accounts, Holdings, Settings) in an Orca-style
  shell. Tokens in `web/src/index.css` copied from Orca's renderer CSS
  (shadcn neutral, dark default, system font, smaller type).
- Local Postgres moved to compose project `financially-v2` on host port 5434 so
  v1's database on 5433 is untouched.

## Bug found on the way
`cn()` used plain `twMerge`, which reads custom sizes like `text-body` as colors,
so `cn("text-body", "text-dim")` dropped the size everywhere (v1 too). Fixed in
`web/src/lib/utils.ts` with `extendTailwindMerge` registering the type roles.

## Carried forward
- `POST /fx/rates/refresh` is callable by any signed-in user. With open signup
  that needs a cron token before V5.
