CREATE TABLE users (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    email         text NOT NULL,
    username      text NOT NULL,
    password_hash text NOT NULL,
    invite_code   text NOT NULL UNIQUE,
    invited_by    bigint REFERENCES users (id),
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX users_email_key ON users (lower(email));

-- 只存令牌的 SHA-256，数据库泄露也不能直接冒用会话。
CREATE TABLE sessions (
    token_hash bytea PRIMARY KEY,
    user_id    bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    expires_at timestamptz NOT NULL
);
CREATE INDEX sessions_user_id_idx ON sessions (user_id);

-- 账户余额是流水之和。冻结和解冻同时改两列，不算收支。
CREATE TABLE ledger_entries (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id         bigint NOT NULL REFERENCES users (id),
    kind            text NOT NULL CHECK (kind IN ('deposit', 'card_open', 'card_topup', 'card_refund', 'withdrawal', 'freeze', 'unfreeze', 'adjustment')),
    ref_no          text NOT NULL UNIQUE,
    available_delta numeric(20, 2) NOT NULL DEFAULT 0,
    frozen_delta    numeric(20, 2) NOT NULL DEFAULT 0,
    created_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ledger_entries_user_idx ON ledger_entries (user_id, created_at DESC);

-- 只存卡号前六后四，不存完整卡号和 CVV。
CREATE TABLE cards (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id    bigint NOT NULL REFERENCES users (id),
    bin        text NOT NULL CHECK (bin ~ '^[0-9]{6}$'),
    last4      text NOT NULL CHECK (last4 ~ '^[0-9]{4}$'),
    holder     text NOT NULL,
    balance    numeric(20, 2) NOT NULL DEFAULT 0,
    status     text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'frozen', 'deleted')),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX cards_user_idx ON cards (user_id, created_at DESC);

CREATE TABLE card_transactions (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    card_id    bigint NOT NULL REFERENCES cards (id),
    amount     numeric(20, 2) NOT NULL,
    fee        numeric(20, 2) NOT NULL DEFAULT 0,
    status     text NOT NULL CHECK (status IN ('pending', 'settled', 'declined')),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX card_transactions_card_idx ON card_transactions (card_id, created_at DESC);
