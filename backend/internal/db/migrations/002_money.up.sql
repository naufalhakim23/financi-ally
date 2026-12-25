-- V1 money: accounts, categories, signed transactions, transfers.
--
-- Ownership is enforced by the database, not by remembering a WHERE clause:
-- every child row carries user_id and references its parent by (id, user_id),
-- so a transaction can never point at another user's account or category.

CREATE TABLE accounts (
    id                    uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id               uuid        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name                  text        NOT NULL CHECK (length(trim(name)) > 0),
    kind                  text        NOT NULL CHECK (kind IN
                            ('cash', 'bank', 'ewallet', 'credit_card', 'loan', 'brokerage', 'crypto_wallet', 'other')),
    currency              char(3)     NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    -- Signed. A credit card or loan starts negative: what you owe.
    opening_balance_minor bigint      NOT NULL DEFAULT 0,
    archived              boolean     NOT NULL DEFAULT false,
    created_at            timestamptz NOT NULL DEFAULT now(),
    UNIQUE (id, user_id)
);
CREATE INDEX accounts_user_id_idx ON accounts(user_id);

CREATE TABLE categories (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    uuid        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name       text        NOT NULL CHECK (length(trim(name)) > 0),
    kind       text        NOT NULL CHECK (kind IN ('income', 'expense')),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (id, user_id),
    UNIQUE (user_id, kind, name)
);

-- amount_minor is signed in the account's currency: + money in, - money out.
-- A transfer is two rows sharing transfer_id (one negative, one positive);
-- they carry no category because moving money is not income or spending.
CREATE TABLE transactions (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      uuid        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    account_id   uuid        NOT NULL,
    date         date        NOT NULL,
    amount_minor bigint      NOT NULL CHECK (amount_minor <> 0),
    category_id  uuid,
    note         text        NOT NULL DEFAULT '',
    transfer_id  uuid,
    created_at   timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (account_id, user_id) REFERENCES accounts(id, user_id) ON DELETE CASCADE,
    FOREIGN KEY (category_id, user_id) REFERENCES categories(id, user_id) ON DELETE SET NULL (category_id),
    CHECK (transfer_id IS NULL OR category_id IS NULL)
);
CREATE INDEX transactions_account_date_idx ON transactions(account_id, date DESC);
CREATE INDEX transactions_user_date_idx ON transactions(user_id, date DESC);
CREATE INDEX transactions_transfer_id_idx ON transactions(transfer_id) WHERE transfer_id IS NOT NULL;
