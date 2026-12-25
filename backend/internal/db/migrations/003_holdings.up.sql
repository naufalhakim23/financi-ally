-- V2 holdings: instruments, prices, trades, and the positions view.
--
-- Instruments and their fetched prices are global: BBCA.JK is the same stock
-- for everyone, so it is fetched once. A MANUAL instrument (a fund, a private
-- holding, a ticker Yahoo lost) belongs to one user, and only that user can
-- price it, so with open signup nobody can move someone else's net worth.

CREATE TABLE instruments (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    exchange      text        NOT NULL CHECK (exchange IN ('IDX', 'US', 'CRYPTO', 'MANUAL')),
    symbol        text        NOT NULL CHECK (symbol ~ '^[A-Z0-9.\-]{1,20}$'),
    name          text        NOT NULL CHECK (length(trim(name)) > 0),
    currency      char(3)     NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    -- What the price source calls it: BBCA.JK on Yahoo, bitcoin on CoinGecko.
    source_symbol text        NOT NULL DEFAULT '',
    owner_user_id uuid        REFERENCES users(id) ON DELETE CASCADE,
    created_at    timestamptz NOT NULL DEFAULT now(),
    CHECK ((exchange = 'MANUAL') = (owner_user_id IS NOT NULL))
);
CREATE UNIQUE INDEX instruments_public_symbol_idx ON instruments(exchange, symbol) WHERE owner_user_id IS NULL;
CREATE UNIQUE INDEX instruments_manual_symbol_idx ON instruments(owner_user_id, symbol) WHERE owner_user_id IS NOT NULL;

-- One close per instrument per day, in the instrument's currency.
CREATE TABLE prices (
    instrument_id uuid        NOT NULL REFERENCES instruments(id) ON DELETE CASCADE,
    date          date        NOT NULL,
    close         numeric     NOT NULL CHECK (close > 0),
    source        text        NOT NULL,
    PRIMARY KEY (instrument_id, date)
);

-- price is per unit in the instrument's currency; fee_minor is in the same
-- currency. The account is the brokerage or wallet the position sits in. A
-- trade does not move that account's cash (v2 plan: record the transfer).
CREATE TABLE trades (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       uuid        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    account_id    uuid        NOT NULL,
    instrument_id uuid        NOT NULL REFERENCES instruments(id),
    date          date        NOT NULL,
    side          text        NOT NULL CHECK (side IN ('buy', 'sell')),
    qty           numeric     NOT NULL CHECK (qty > 0),
    price         numeric     NOT NULL CHECK (price >= 0),
    fee_minor     bigint      NOT NULL DEFAULT 0 CHECK (fee_minor >= 0),
    note          text        NOT NULL DEFAULT '',
    created_at    timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (account_id, user_id) REFERENCES accounts(id, user_id) ON DELETE CASCADE
);
CREATE INDEX trades_user_instrument_idx ON trades(user_id, instrument_id, date);

-- Average-cost method: avg cost is buy cost (price plus fee) over bought qty
-- and is unchanged by sells. Fees are minor units, so they're added in
-- numeric major units with the currency's scale applied in Go, not here:
-- buy_fee_minor is returned raw.
CREATE VIEW positions AS
SELECT user_id, instrument_id,
       SUM(CASE side WHEN 'buy' THEN qty ELSE -qty END)          AS qty,
       SUM(CASE side WHEN 'buy' THEN qty ELSE 0 END)             AS bought_qty,
       SUM(CASE side WHEN 'buy' THEN qty * price ELSE 0 END)     AS bought_cost,
       SUM(CASE side WHEN 'buy' THEN fee_minor ELSE 0 END)       AS buy_fee_minor
FROM trades
GROUP BY user_id, instrument_id;
