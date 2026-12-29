-- TRON 和 Solana 用固定地址收款，靠唯一金额认人。
CREATE TABLE exact_orders (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id    bigint NOT NULL REFERENCES users (id),
    chain      text NOT NULL,
    address    text NOT NULL,
    pay_amount numeric(20, 6) NOT NULL CHECK (pay_amount > 0),
    paid       boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL
);
CREATE INDEX exact_orders_amount_idx ON exact_orders (chain, pay_amount, created_at);
CREATE INDEX exact_orders_user_idx ON exact_orders (user_id, id DESC);

-- 收款地址的全部 USDT 转入；user_id 为空表示没对上订单，等人工认领。
CREATE TABLE exact_transfers (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    chain        text NOT NULL,
    tx_hash      text NOT NULL,
    from_address text NOT NULL,
    amount       numeric(38, 6) NOT NULL,
    paid_at      timestamptz NOT NULL,
    user_id      bigint REFERENCES users (id),
    UNIQUE (chain, tx_hash, from_address, amount)
);
CREATE INDEX exact_transfers_user_idx ON exact_transfers (user_id);
