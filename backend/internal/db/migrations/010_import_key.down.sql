DROP INDEX IF EXISTS transactions_import_key;
ALTER TABLE transactions DROP COLUMN IF EXISTS import_key;
