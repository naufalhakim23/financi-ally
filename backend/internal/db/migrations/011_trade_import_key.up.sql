-- Same guard as 010, for trades imported from a broker CSV. The trade's cash
-- leg has no key of its own: it is only ever written with its trade, so the
-- trade's key covers both.
ALTER TABLE trades ADD COLUMN import_key text;
CREATE UNIQUE INDEX trades_import_key ON trades (user_id, account_id, import_key) WHERE import_key IS NOT NULL;
