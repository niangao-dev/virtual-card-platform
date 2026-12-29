package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

var (
	ErrTooManyOrders = errors.New("未付款的订单过多")
	ErrNoAmountLeft  = errors.New("这个金额暂时没有可用尾数")
)

type ExactOrder struct {
	ID        int64     `json:"id"`
	Chain     string    `json:"chain"`
	Address   string    `json:"address"`
	PayAmount string    `json:"payAmount"`
	Paid      bool      `json:"paid"`
	Expired   bool      `json:"expired"`
	CreatedAt time.Time `json:"createdAt"`
	ExpiresAt time.Time `json:"expiresAt"`
}

const (
	exactLockID    = 847002
	exactOrderCols = `id, chain, address, pay_amount::text, paid, NOT paid AND expires_at < now(), created_at, expires_at`
)

// CreateExactOrder 在金额后加 0.0001 到 0.0999 的尾数，保证 48 小时内没有第二张订单用同样的金额。
// 页面有效期 1 小时；过期后 24 小时内到的款仍能对上，所以占用期要比两者之和更长。
func (s *Store) CreateExactOrder(ctx context.Context, userID int64, chain, address, amount string) (ExactOrder, error) {
	var o ExactOrder
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, exactLockID); err != nil {
			return err
		}
		var open int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM exact_orders WHERE user_id = $1 AND chain = $2 AND NOT paid AND expires_at > now()`, userID, chain).Scan(&open); err != nil {
			return err
		}
		if open >= 3 {
			return ErrTooManyOrders
		}
		rows, err := tx.Query(ctx, `INSERT INTO exact_orders (user_id, chain, address, pay_amount, expires_at)
			SELECT $1, $4, $2, v.pay, now() + interval '1 hour'
			FROM (SELECT $3::text::numeric + n / 10000.0 AS pay FROM generate_series(1, 999) n) v
			WHERE NOT EXISTS (SELECT 1 FROM exact_orders o WHERE o.chain = $4 AND o.pay_amount = v.pay AND o.created_at > now() - interval '48 hours')
			ORDER BY random() LIMIT 1 RETURNING `+exactOrderCols, userID, address, amount, chain)
		if err != nil {
			return err
		}
		o, err = pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[ExactOrder])
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoAmountLeft
		}
		return err
	})
	return o, err
}

func (s *Store) ExactOrders(ctx context.Context, userID int64) ([]ExactOrder, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+exactOrderCols+` FROM exact_orders
		WHERE user_id = $1 AND created_at > now() - interval '48 hours' ORDER BY id DESC LIMIT 20`, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[ExactOrder])
}

type ExactTransfer struct {
	TxHash, From, Units string // Units 是链上最小单位的整数
	Decimals            int
	At                  time.Time
}

// SaveExactTransfers 登记转入并按精确金额匹配订单，对不上的留给人工；游标是区块号或毫秒时间戳，由各链自己决定。
func (s *Store) SaveExactTransfers(ctx context.Context, chain, address string, list []ExactTransfer, cursor int64, rule DepositRule) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		for _, t := range list {
			var id int64
			err := tx.QueryRow(ctx, `INSERT INTO exact_transfers (chain, tx_hash, from_address, amount, paid_at)
				VALUES ($5, $1, $2, ($3::text || 'e-' || $6::int)::numeric, $4) ON CONFLICT DO NOTHING RETURNING id`, t.TxHash, t.From, t.Units, t.At, chain, t.Decimals).Scan(&id)
			if errors.Is(err, pgx.ErrNoRows) {
				continue // 已经处理过
			}
			if err != nil {
				return err
			}
			var userID int64
			err = tx.QueryRow(ctx, `UPDATE exact_orders o SET paid = true FROM exact_transfers t
				WHERE t.id = $1 AND o.chain = t.chain AND o.pay_amount = t.amount AND o.address = $2 AND NOT o.paid
					AND t.paid_at >= o.created_at - interval '1 minute' AND t.paid_at <= o.expires_at + interval '24 hours'
				RETURNING o.user_id`, id, address).Scan(&userID)
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			if err := creditExact(ctx, tx, id, userID, rule); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `UPDATE chain_cursors SET next_block = greatest(next_block, $1) WHERE chain = $2`, cursor, chain)
		return err
	})
}

// creditExact 扣除比例手续费和固定费用后入账，金额太小扣完不剩时只登记归属。
func creditExact(ctx context.Context, tx pgx.Tx, transferID, userID int64, rule DepositRule) error {
	_, err := tx.Exec(ctx, `WITH t AS (UPDATE exact_transfers SET user_id = $2 WHERE id = $1 AND user_id IS NULL RETURNING id, chain, amount),
			n AS (SELECT id, chain, trunc(amount * (1 - $3::text::numeric / 100) - $4::text::numeric, 2) AS net FROM t)
		INSERT INTO ledger_entries (user_id, kind, ref_no, available_delta) SELECT $2, 'deposit', 'DP-' || chain || '-' || id, net FROM n WHERE net > 0`,
		transferID, userID, rule.FeePercent, rule.FixedFee)
	return err
}

type UnmatchedTransfer struct {
	Chain, TxHash, From, Amount string
	At                          time.Time
}

// UnmatchedExact 不列 1 USDT 以下的转入，那些多是垃圾小额，会把真正的充值挤出列表。
func (s *Store) UnmatchedExact(ctx context.Context) ([]UnmatchedTransfer, error) {
	rows, err := s.pool.Query(ctx, `SELECT chain, tx_hash, from_address, amount::text, paid_at FROM exact_transfers WHERE user_id IS NULL AND amount >= 1 ORDER BY id DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[UnmatchedTransfer])
}

// ClaimExact 把一笔没对上的转入记到指定用户名下。
func (s *Store) ClaimExact(ctx context.Context, chain, txHash, email string, rule DepositRule) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var userID int64
		err := tx.QueryRow(ctx, `SELECT id FROM users WHERE lower(email) = lower($1)`, email).Scan(&userID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id FROM exact_transfers WHERE chain = $2 AND tx_hash = $1 AND user_id IS NULL FOR UPDATE`, txHash, chain)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			return errors.New("没有这笔待认领的转入")
		}
		for _, id := range ids {
			if err := creditExact(ctx, tx, id, userID, rule); err != nil {
				return err
			}
		}
		return nil
	})
}
