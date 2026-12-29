ALTER TABLE users
    ADD COLUMN status text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'restricted', 'banned')),
    ADD COLUMN risk_since timestamptz NOT NULL DEFAULT '-infinity', -- 解封后只看之后的交易
    ADD COLUMN deposit_address text UNIQUE,
    ADD COLUMN announcement_read_id bigint NOT NULL DEFAULT 0;

ALTER TABLE ledger_entries DROP CONSTRAINT ledger_entries_kind_check;
ALTER TABLE ledger_entries ADD CONSTRAINT ledger_entries_kind_check CHECK (kind IN
    ('deposit', 'card_open', 'card_topup', 'card_refund', 'withdrawal', 'freeze', 'unfreeze', 'adjustment', 'risk_seize', 'risk_return'));

ALTER TABLE cards
    ADD COLUMN provider_card_id bigint UNIQUE,
    ADD COLUMN product_code text NOT NULL DEFAULT '',
    ADD COLUMN network text NOT NULL DEFAULT '',
    ADD COLUMN note text NOT NULL DEFAULT '';

ALTER TABLE card_transactions
    ADD COLUMN provider_tx_id bigint UNIQUE,
    ADD COLUMN kind text NOT NULL DEFAULT 'settlement',
    ADD COLUMN merchant text NOT NULL DEFAULT '',
    ADD COLUMN currency text NOT NULL DEFAULT 'USD';

-- 开卡订单：先落库并冻结资金，再请求渠道；重试始终用同一个幂等键和请求体。
CREATE TABLE card_orders (
    id               bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id          bigint NOT NULL REFERENCES users (id),
    client_key       text NOT NULL,
    idempotency_key  text NOT NULL UNIQUE,
    product_code     text NOT NULL,
    network          text NOT NULL,
    amount           numeric(20, 2) NOT NULL CHECK (amount > 0),
    fee              numeric(20, 2) NOT NULL CHECK (fee >= 0),
    note             text NOT NULL DEFAULT '',
    request_body     text NOT NULL,
    status           text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'success', 'failed')),
    attempts         int NOT NULL DEFAULT 0,
    next_attempt_at  timestamptz NOT NULL DEFAULT now(),
    provider_order   text NOT NULL DEFAULT '',
    message          text NOT NULL DEFAULT '',
    created_at       timestamptz NOT NULL DEFAULT now(),
    UNIQUE (user_id, client_key)
);
CREATE INDEX card_orders_pending_idx ON card_orders (next_attempt_at) WHERE status = 'pending';

-- 链上已确认的转入。同一用户同一条链累计达到门槛后合并入账。
CREATE TABLE deposits (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id     bigint NOT NULL REFERENCES users (id),
    chain       text NOT NULL,
    tx_hash     text NOT NULL,
    log_index   bigint NOT NULL,
    amount      numeric(38, 18) NOT NULL,
    ledger_ref  text,
    created_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (chain, tx_hash, log_index)
);
CREATE INDEX deposits_user_idx ON deposits (user_id, chain);
CREATE TABLE chain_cursors (chain text PRIMARY KEY, next_block bigint NOT NULL);

CREATE TABLE risk_events (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id    bigint NOT NULL REFERENCES users (id),
    action     text NOT NULL CHECK (action IN ('restrict', 'ban', 'unban')),
    reason     text NOT NULL,
    seized     numeric(20, 2) NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX risk_events_user_idx ON risk_events (user_id, id DESC);

CREATE TABLE announcements (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    title      text NOT NULL,
    body       text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
