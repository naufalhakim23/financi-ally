-- A trade can record its cash leg as a transaction in the same account.
-- Deleting the trade deletes it; deleting the transaction just unlinks it.
ALTER TABLE trades ADD COLUMN cash_tx_id uuid REFERENCES transactions(id) ON DELETE SET NULL;
