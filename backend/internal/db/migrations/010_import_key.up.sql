-- Rows from a bank CSV carry a key derived from the row (date, amount,
-- description, and which copy of an identical row it is). The unique index is
-- what stops a re-import or a double submit from posting twice; an app-side
-- check alone let ~96 duplicates a day through in v1 (decision log 0008).
ALTER TABLE transactions ADD COLUMN import_key text;
CREATE UNIQUE INDEX transactions_import_key ON transactions (user_id, account_id, import_key) WHERE import_key IS NOT NULL;
