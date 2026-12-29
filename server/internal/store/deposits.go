package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// DepositAddress 返回用户的专属地址，第一次用 derive 生成并固定下来。
func (s *Store) DepositAddress(ctx context.Context, userID int64, derive func(uint32) (string, error)) (string, error) {
	var addr *string
	if err := s.pool.QueryRow(ctx, `SELECT deposit_address FROM users WHERE id = $1`, userID).Scan(&addr); err != nil {
		return "", err
	}
	if addr != nil {
		return *addr, nil
	}
	if userID > 1<<31-1 {
		return "", errors.New("用户编号超出地址派生范围")
	}
	a, err := derive(uint32(userID))
	if err != nil {
		return "", err
	}
	err = s.pool.QueryRow(ctx, `UPDATE users SET deposit_address = coalesce(deposit_address, $2) WHERE id = $1 RETURNING deposit_address`, userID, a).Scan(&a)
	return a, err
}

func (s *Store) DepositAddresses(ctx context.Context) ([]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT deposit_address FROM users WHERE deposit_address IS NOT NULL ORDER BY id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// ChainCursor 返回下一个要扫描的区块；第一次运行从 start 开始。
func (s *Store) ChainCursor(ctx context.Context, chain string, start int64) (int64, error) {
	var n int64
	err := s.pool.QueryRow(ctx, `INSERT INTO chain_cursors (chain, next_block) VALUES ($1, $2)
		ON CONFLICT (chain) DO UPDATE SET chain = excluded.chain RETURNING next_block`, chain, start).Scan(&n)
	return n, err
}

type Transfer struct {
	TxHash   string
	LogIndex int64
	Block    int64
	From, To string
	Units    string // 链上最小单位的整数
}

// DepositRule 的 FixedFee 只用于固定地址收款的链。
type DepositRule struct{ Min, FeePercent, FixedFee string }

// SaveTransfers 在一个事务里登记转入、合并入账并推进游标，重复扫描不会重复入账。
func (s *Store) SaveTransfers(ctx context.Context, chain string, decimals int, list []Transfer, next int64, rule DepositRule) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		for _, t := range list {
			var userID int64
			err := tx.QueryRow(ctx, `SELECT id FROM users WHERE lower(deposit_address) = lower($1) FOR UPDATE`, t.To).Scan(&userID)
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO deposits (user_id, chain, tx_hash, log_index, amount)
				VALUES ($1, $2, $3, $4, $5::text::numeric / power(10::numeric, $6::int)) ON CONFLICT DO NOTHING`,
				userID, chain, t.TxHash, t.LogIndex, t.Units, decimals); err != nil {
				return err
			}
			// 未入账的累计够门槛就一次入账；扣费后向下保留两位小数
			if _, err := tx.Exec(ctx, `WITH due AS (
					SELECT sum(amount) AS total, 'DP-' || $2 || '-' || max(id) AS ref FROM deposits
					WHERE user_id = $1 AND chain = $2 AND ledger_ref IS NULL HAVING sum(amount) >= $3::text::numeric),
				entry AS (INSERT INTO ledger_entries (user_id, kind, ref_no, available_delta)
					SELECT $1, 'deposit', ref, trunc(total * (1 - $4::text::numeric / 100), 2) FROM due RETURNING ref_no)
				UPDATE deposits SET ledger_ref = entry.ref_no FROM entry
				WHERE user_id = $1 AND chain = $2 AND ledger_ref IS NULL`, userID, chain, rule.Min, rule.FeePercent); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `UPDATE chain_cursors SET next_block = $2 WHERE chain = $1`, chain, next)
		return err
	})
}

type DepositRow struct {
	Chain     string    `json:"chain"`
	TxHash    string    `json:"txHash"`
	Amount    string    `json:"amount"`
	Credited  bool      `json:"credited"`
	CreatedAt time.Time `json:"createdAt"`
}

func (s *Store) Deposits(ctx context.Context, userID int64) ([]DepositRow, error) {
	rows, err := s.pool.Query(ctx, `SELECT chain, tx_hash, trim_scale(amount)::text, ledger_ref IS NOT NULL, created_at
		FROM deposits WHERE user_id = $1
		UNION ALL SELECT chain, tx_hash, trim_scale(amount)::text, true, paid_at FROM exact_transfers WHERE user_id = $1
		ORDER BY created_at DESC LIMIT 50`, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[DepositRow])
}
