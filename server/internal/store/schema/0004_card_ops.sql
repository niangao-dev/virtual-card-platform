-- 卡片充值、退款、销卡：先落库再请求渠道，重试始终用同一个幂等键和请求体。
CREATE TABLE card_ops (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id         bigint NOT NULL REFERENCES users (id),
    card_id         bigint NOT NULL REFERENCES cards (id),
    kind            text NOT NULL CHECK (kind IN ('topup', 'refund', 'delete')),
    amount          numeric(20, 2) NOT NULL CHECK (amount >= 0), -- 销卡为 0，实际退回以渠道为准
    fee_percent     int NOT NULL DEFAULT 0 CHECK (fee_percent BETWEEN 0 AND 100), -- 退款附加费
    credited        numeric(20, 2) NOT NULL DEFAULT 0,
    client_key      text NOT NULL,
    idempotency_key text NOT NULL UNIQUE,
    request_body    text NOT NULL,
    status          text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'success', 'failed')),
    attempts        int NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    provider_order  text NOT NULL DEFAULT '',
    message         text NOT NULL DEFAULT '',
    created_at      timestamptz NOT NULL DEFAULT now(),
    finished_at     timestamptz,
    UNIQUE (user_id, client_key),
    CHECK (kind = 'delete' OR amount > 0)
);
-- 同一张卡同时只能有一个进行中的操作
CREATE UNIQUE INDEX card_ops_pending_card_idx ON card_ops (card_id) WHERE status = 'pending';
CREATE INDEX card_ops_user_idx ON card_ops (user_id, id DESC);
