-- V3 SBN: Indonesian government bonds (ORI, SBR, ST, FR).
--
-- An SBN instrument is private to the user who adds it, like MANUAL: its
-- coupon and maturity are typed in, and a typo must not reach anyone else.
-- Quantity is face value in IDR and price is per 1 IDR of face value, so a
-- bond held to maturity is valued at qty × 1 (its face value).

ALTER TABLE instruments DROP CONSTRAINT instruments_exchange_check;
ALTER TABLE instruments ADD CONSTRAINT instruments_exchange_check
    CHECK (exchange IN ('IDX', 'US', 'CRYPTO', 'MANUAL', 'SBN'));
ALTER TABLE instruments DROP CONSTRAINT instruments_check;
ALTER TABLE instruments ADD CONSTRAINT instruments_owner_check
    CHECK ((exchange IN ('MANUAL', 'SBN')) = (owner_user_id IS NOT NULL));

ALTER TABLE instruments
    ADD COLUMN coupon_rate numeric CHECK (coupon_rate >= 0 AND coupon_rate < 100), -- % a year, e.g. 6.25
    ADD COLUMN maturity    date,
    ADD COLUMN coupon_freq smallint CHECK (coupon_freq IN (1, 2, 4, 12)),           -- coupons a year
    ADD CONSTRAINT instruments_sbn_check CHECK (
        (exchange = 'SBN') = (coupon_rate IS NOT NULL AND maturity IS NOT NULL AND coupon_freq IS NOT NULL));
