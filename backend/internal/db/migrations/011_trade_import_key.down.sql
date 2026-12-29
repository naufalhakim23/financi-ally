DROP INDEX IF EXISTS trades_import_key;
ALTER TABLE trades DROP COLUMN IF EXISTS import_key;
