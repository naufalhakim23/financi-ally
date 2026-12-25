DELETE FROM trades WHERE instrument_id IN (SELECT id FROM instruments WHERE exchange = 'SBN');
DELETE FROM instruments WHERE exchange = 'SBN';
ALTER TABLE instruments DROP CONSTRAINT instruments_sbn_check;
ALTER TABLE instruments DROP COLUMN coupon_rate, DROP COLUMN maturity, DROP COLUMN coupon_freq;
ALTER TABLE instruments DROP CONSTRAINT instruments_owner_check;
ALTER TABLE instruments ADD CONSTRAINT instruments_check CHECK ((exchange = 'MANUAL') = (owner_user_id IS NOT NULL));
ALTER TABLE instruments DROP CONSTRAINT instruments_exchange_check;
ALTER TABLE instruments ADD CONSTRAINT instruments_exchange_check
    CHECK (exchange IN ('IDX', 'US', 'CRYPTO', 'MANUAL'));
