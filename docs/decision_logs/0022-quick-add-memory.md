# 0022: quick-add remembers the last account and category

Most daily entries repeat: same e-wallet, same category. Quick-add used to
open on the first account with no category every time. Now it starts where
the last save ended.

- Stored in the existing per-browser prefs (`lastAccountId`, `lastCategory`
  per expense/income), not the server: it is a convenience, and losing it
  costs one click.
- Account order: the one in view on the Accounts screen, then the last one
  used, then the first. Category: the last one saved for that type, if it
  still exists. Switching type re-picks the category, which also fixes a stale
  expense category being sent with an income.
- Picking "None" is remembered too.
