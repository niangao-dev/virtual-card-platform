package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

var (
	ErrCardBusy   = errors.New("卡片有进行中的操作")
	ErrCardFrozen = errors.New("卡片已冻结")
)

type NewCardOp struct {
	CardID                                        int64
	Kind, Amount, ClientKey, IdempotencyKey, Body string
	FeePercent                                    int
}

func (s *Store) CardOpExists(ctx context.Context, userID int64, clientKey string) (ok bool, err error) {
	err = s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM card_ops WHERE user_id = $1 AND client_key = $2)`, userID, clientKey).Scan(&ok)
	return ok, err
}

// CreateCardOp 登记操作，充值同时冻结资金。重复提交同一个 ClientKey 不会再做一次。
func (s *Store) CreateCardOp(ctx context.Context, userID int64, o NewCardOp) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// 锁住用户行，同一用户的扣款排队进行
		var account, card string
		if err := tx.QueryRow(ctx, `SELECT status FROM users WHERE id = $1 FOR UPDATE`, userID).Scan(&account); err != nil {
			return err
		}
		var dup bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM card_ops WHERE user_id = $1 AND client_key = $2)`, userID, o.ClientKey).Scan(&dup); err != nil || dup {
			return err
		}
		err := tx.QueryRow(ctx, `SELECT status FROM cards WHERE id = $1 AND user_id = $2 AND status <> 'deleted' AND provider_card_id IS NOT NULL FOR UPDATE`,
			o.CardID, userID).Scan(&card)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if o.Kind != "delete" && card != "active" {
			return ErrCardFrozen
		}
		// 受限账户仍可退款和销卡，只是不能再往卡里充钱
		if o.Kind == "topup" && account != "active" {
			return ErrRestricted
		}
		var id int64
		err = tx.QueryRow(ctx, `INSERT INTO card_ops (user_id, card_id, kind, amount, fee_percent, client_key, idempotency_key, request_body)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8) ON CONFLICT (card_id) WHERE status = 'pending' DO NOTHING RETURNING id`,
			userID, o.CardID, o.Kind, o.Amount, o.FeePercent, o.ClientKey, o.IdempotencyKey, o.Body).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrCardBusy
		}
		if err != nil || o.Kind != "topup" {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO ledger_entries (user_id, kind, ref_no, available_delta, frozen_delta)
			SELECT user_id, 'freeze', 'CP' || id || '-F', -amount, amount FROM card_ops WHERE id = $1`, id); err != nil {
			return err
		}
		var enough bool
		if err := tx.QueryRow(ctx, `SELECT coalesce(sum(available_delta), 0) >= 0 FROM ledger_entries WHERE user_id = $1`, userID).Scan(&enough); err != nil {
			return err
		}
		if !enough {
			return ErrInsufficient
		}
		return nil
	})
}

type DueCardOp struct {
	ID             int64
	Kind           string
	ProviderCardID int64
	IdempotencyKey string
	RequestBody    string
	Attempts       int
}

// ClaimCardOps 的重查规则与 ClaimCardOrders 相同。
func (s *Store) ClaimCardOps(ctx context.Context, limit int) ([]DueCardOp, error) {
	rows, err := s.pool.Query(ctx, `UPDATE card_ops o SET attempts = attempts + 1,
			next_attempt_at = now() + interval '1 second' * (60 + least(300, 5 * power(2, least(attempts, 6))))
		FROM cards c WHERE c.id = o.card_id AND o.id IN (SELECT id FROM card_ops WHERE status = 'pending' AND next_attempt_at <= now()
			ORDER BY next_attempt_at LIMIT $1 FOR UPDATE SKIP LOCKED)
		RETURNING o.id, o.kind, c.provider_card_id, o.idempotency_key, o.request_body, o.attempts`, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[DueCardOp])
}

func (s *Store) DeferCardOp(ctx context.Context, id int64, providerOrder string, after time.Duration) error {
	_, err := s.pool.Exec(ctx, `UPDATE card_ops SET provider_order = coalesce(nullif($2, ''), provider_order),
		next_attempt_at = now() + interval '1 second' * $3 WHERE id = $1 AND status = 'pending'`, id, providerOrder, after.Seconds())
	return err
}

// CompleteCardOp 入账并结束操作。credit 是渠道实际退回的金额，充值时不用。重复调用不会重复入账。
func (s *Store) CompleteCardOp(ctx context.Context, id int64, providerOrder, credit string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if credit == "" {
			credit = "0"
		}
		var kind string
		err := tx.QueryRow(ctx, `UPDATE card_ops SET status = 'success', finished_at = now(), provider_order = coalesce(nullif($2, ''), provider_order),
				credited = CASE kind WHEN 'topup' THEN 0
					WHEN 'refund' THEN trunc(least($3::text::numeric, amount) * (100 - fee_percent) / 100, 2)
					ELSE trunc($3::text::numeric * (100 - fee_percent) / 100, 2) END
			WHERE id = $1 AND status = 'pending' RETURNING kind`, id, providerOrder, credit).Scan(&kind)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if kind == "topup" {
			_, err = tx.Exec(ctx, `INSERT INTO ledger_entries (user_id, kind, ref_no, available_delta, frozen_delta)
				SELECT user_id, 'unfreeze', 'CP' || id || '-U', amount, -amount FROM card_ops WHERE id = $1
				UNION ALL SELECT user_id, 'card_topup', 'CP' || id, -amount, 0 FROM card_ops WHERE id = $1`, id)
			return err
		}
		if kind == "delete" {
			if _, err := tx.Exec(ctx, `UPDATE cards SET status = 'deleted', balance = 0 WHERE id = (SELECT card_id FROM card_ops WHERE id = $1)`, id); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `INSERT INTO ledger_entries (user_id, kind, ref_no, available_delta)
			SELECT user_id, 'card_refund', 'CP' || id, credited FROM card_ops WHERE id = $1 AND credited > 0`, id)
		return err
	})
}

// FailCardOp 只能在渠道明确失败时调用，充值冻结的资金会退回。
func (s *Store) FailCardOp(ctx context.Context, id int64, providerOrder, message string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE card_ops SET status = 'failed', finished_at = now(), message = $3,
			provider_order = coalesce(nullif($2, ''), provider_order) WHERE id = $1 AND status = 'pending'`, id, providerOrder, message)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO ledger_entries (user_id, kind, ref_no, available_delta, frozen_delta)
			SELECT user_id, 'unfreeze', 'CP' || id || '-U', amount, -amount FROM card_ops WHERE id = $1 AND kind = 'topup'`, id)
		return err
	})
}

type CardOpRow struct {
	ID        int64     `json:"id"`
	CardID    int64     `json:"cardId"`
	Card      string    `json:"card"`
	Kind      string    `json:"kind"`
	Amount    string    `json:"amount"`
	Credited  string    `json:"credited"`
	Status    string    `json:"status"`
	Message   string    `json:"message"`
	CreatedAt time.Time `json:"createdAt"`
}

// CardOps 返回进行中的、一小时内成功的和一天内失败的操作。
func (s *Store) CardOps(ctx context.Context, userID int64) ([]CardOpRow, error) {
	rows, err := s.pool.Query(ctx, `SELECT o.id, o.card_id, c.bin || '******' || c.last4, o.kind, o.amount::text, o.credited::text, o.status, o.message, o.created_at
		FROM card_ops o JOIN cards c ON c.id = o.card_id WHERE o.user_id = $1 AND (o.status = 'pending'
			OR (o.status = 'success' AND o.finished_at > now() - interval '1 hour') OR (o.status = 'failed' AND o.finished_at > now() - interval '1 day'))
		ORDER BY o.id DESC LIMIT 50`, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[CardOpRow])
}

type StuckCardOp struct {
	ID                                 int64
	Email, Kind, Amount, ProviderOrder string
	ProviderCardID                     int64
	Attempts                           int
	CreatedAt                          time.Time
}

// StuckCardOps 列出超过 10 分钟没有结果的操作。
func (s *Store) StuckCardOps(ctx context.Context) ([]StuckCardOp, error) {
	rows, err := s.pool.Query(ctx, `SELECT o.id, u.email, o.kind, o.amount::text, o.provider_order, c.provider_card_id, o.attempts, o.created_at
		FROM card_ops o JOIN users u ON u.id = o.user_id JOIN cards c ON c.id = o.card_id
		WHERE o.status = 'pending' AND o.created_at < now() - interval '10 minutes' ORDER BY o.id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[StuckCardOp])
}

// ResolveCardOp 由管理员在渠道后台核实后手动结束操作。
func (s *Store) ResolveCardOp(ctx context.Context, id int64, success bool, credit string) error {
	var kind string
	err := s.pool.QueryRow(ctx, `SELECT kind FROM card_ops WHERE id = $1 AND status = 'pending'`, id).Scan(&kind)
	if errors.Is(err, pgx.ErrNoRows) {
		return errors.New("没有这笔进行中的操作")
	}
	if err != nil {
		return err
	}
	if !success {
		return s.FailCardOp(ctx, id, "", "操作失败")
	}
	if (kind == "topup") != (credit == "") {
		return errors.New("退款和销卡成功时必须填渠道实际退回的金额，充值不用填")
	}
	return s.CompleteCardOp(ctx, id, "", credit)
}
