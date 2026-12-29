# 0025: picture parsing

v2 takes on LLM parsing at the owner's request, reversing its earlier
non-goal. A receipt or a bank / e-wallet transfer screenshot becomes draft
rows in the same review screen as a bank CSV, and nothing is saved until the
user imports them. Ports the PR #19 (v1) approach, minus stored images.

- **Flow:** `POST /accounts/{id}/scan` with a base64 picture → rows shaped
  like an import preview (`ImportRow`, now with an optional suggested
  `category_id`) → the user checks them → the existing
  `POST /accounts/{id}/import`. No second save path.
- **Model:** Claude Haiku 4.5 (`SCAN_MODEL`), one call with structured output
  (`transactions[]`: date, description, currency, amount, direction,
  category_id). The account's real category ids are offered; a suggestion is
  kept only if the id exists and its kind matches the direction.
- **Untrusted output:** amounts go through `money.ToMinor`, a currency other
  than the account's is a row error, a missing date is today (visible in the
  review), descriptions are cut to 120 runes.
- **Stand-in:** with no `ANTHROPIC_API_KEY` (or `SCAN_MOCK=true`) every
  picture gives one fixed coffee, so the whole path runs offline. Production
  refuses to boot with no key unless `SCAN_MOCK=true`.
- **Cost:** `scan_usage` (migration 012) counts scans per user per UTC day
  (`SCAN_DAILY_LIMIT`, default 20). The count is claimed after the free checks
  (type sniffed from the bytes, 2 MB cap) and before the model call, so a loop
  stops at the cap and a rejected file costs nothing. A failed call still
  spends its scan.
- **Pictures aren't kept.** The browser downscales to 1568 px JPEG first;
  the server reads the bytes for the one call and drops them.
- **Duplicates:** rows get the same `import_key` as a CSV row would, so
  scanning the same receipt twice shows "already imported".
- Not tested: a real-key run against Claude (no key in this environment).
