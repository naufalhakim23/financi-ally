# 0023: bank CSV import

Every Indonesian bank's internet banking exports a statement, but no two look
alike (BCA: title lines, `;`, `1.250.000,00`, a DB/CR column; others: debit
and credit columns, ISO dates). So there is no per-bank parser. There is one
generic one with a column mapping the server guesses and the user fixes.

- **Flow:** upload → `POST /accounts/{id}/import/preview` (nothing saved) →
  review (untick rows, fix columns, set a category on ticked rows) →
  `POST /accounts/{id}/import`. The mapping is remembered per account in the
  browser, so the next month is upload and go.
- **Parsing** (`backend/internal/finance/importcsv.go`, `encoding/csv`):
  delimiter sniffed from `, ; tab`; header row found by keyword in the first
  15 lines (Indonesian and English); decimal comma or dot; signs from `-`,
  trailing `-`, `(…)`, a `DB/CR` suffix, a DB/CR column, or debit/credit
  columns. Dates DMY/MDY/YMD, `29 Des 2026`. A date without a year ("29/12")
  or `PEND` is an error on that row, not a guess.
- **Duplicates are the database's job.** Migration 010 adds
  `transactions.import_key` with a partial unique index on
  `(user_id, account_id, import_key)`; the insert is `ON CONFLICT DO NOTHING`.
  v1 checked in the app and let ~96 duplicates a day through (0008).
  The key is a hash of date, amount, description and which copy of an
  identical row it is, so two real coffees in one file both land and a
  re-import of either skips them. Statements that overlap with different
  copy counts can still slip one through; the preview shows "already
  imported" so it is visible.
- **Limits:** 1 MB / 2,000 rows per file; request bodies capped at 3 MB.
  Files are parsed in memory and not kept.
- `oapi-codegen` is now pinned to v2.8.0 in `make install-tools`; `@latest`
  generated code that needs a newer runtime.
