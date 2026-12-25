-- V3 SBN coupons: posted as income transactions on their payment date.
--
-- One row per coupon already posted, so a coupon is posted once even if the
-- user later deletes or edits its transaction (transaction_id goes NULL).
CREATE TABLE coupon_payments (
    instrument_id  uuid NOT NULL REFERENCES instruments(id) ON DELETE CASCADE,
    account_id     uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    date           date NOT NULL,
    transaction_id uuid REFERENCES transactions(id) ON DELETE SET NULL,
    PRIMARY KEY (instrument_id, account_id, date)
);
