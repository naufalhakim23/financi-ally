# 0021: update balance (reconcile)

People don't type every coffee. For a net-worth app the number that matters is
the balance, so each account gets **Update balance**: type what the bank or
e-wallet app shows, and one transaction for the difference is posted (today,
no category, note "Balance update"). Balances stay opening + sum of
transactions, so the account matches exactly. It is the only path that covers
GoPay, OVO and Dana, which have no export to import.

- Web only: it reuses `POST /transactions`. No migration, no new endpoint.
- Liabilities take the amount owed as a positive number, same as the account
  form, and store it negative.
- The row has no category, so it counts as neither spending nor income. No
  spending report exists yet; when one lands it should leave these rows out
  (a `kind` column then, not now).
- Wrong pick (pending bank transaction)? Delete the row and update again.
