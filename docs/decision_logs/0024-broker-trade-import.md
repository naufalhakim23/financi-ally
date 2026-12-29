# 0024: broker trade CSV import

Same shape as the bank import (0023): upload → `POST /accounts/{id}/trades/import/preview`
→ review → `POST /accounts/{id}/trades/import`. Shown as "Import trades" on
brokerage and crypto accounts.

- **Parsing** (`backend/internal/finance/importtrades.go`) reuses the bank
  reader, date parser and number cleanup. Columns: date, symbol, side
  (`B/Buy/Beli`, `S/Sell/Jual`), quantity in shares or IDX lots (×100), price,
  optional fee. A price like `10.000` is read as Indonesian thousands, since
  quoted prices rarely carry exactly three decimals.
- **Symbols must already exist.** A row whose symbol isn't an instrument yet is
  an error ("add it under Holdings first"), not an auto-created instrument:
  the exchange and currency can't be told from a CSV row.
- **One path for trades.** `CreateTrade` and the import both go through
  `insertTrade`, so the cash leg (`move_cash`) is the same code. The cash leg
  has no key of its own; it is only written when the trade insert wins.
- **Duplicates:** migration 011 adds `trades.import_key` with a partial unique
  index, `ON CONFLICT DO NOTHING`. The key hashes date, symbol, side, qty,
  price, fee and which copy of an identical row it is.
- **All or nothing.** The import is one transaction; positions are checked at
  the end, so row order in the file doesn't matter, and a file that would
  oversell saves nothing.
