package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

var (
	ErrInsufficient = errors.New("余额不足")
	ErrRestricted   = errors.New("账户已被限制")
)

type NewCardOrder struct {
	ClientKey, IdempotencyKey, ProductCode, Network, Amount, Fee, Note, RequestBody string
}

// CreateCardOrders 冻结资金并登记订单，全部成功或全部不做。重复提交同一个 ClientKey 不会再次扣款。
func (s *Store) CreateCardOrders(ctx context.Context, userID int64, orders []NewCardOrder) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// 锁住用户行，同一用户的扣款排队进行
		var status string
		if err := tx.QueryRow(ctx, `SELECT status FROM users WHERE id = $1 FOR UPDATE`, userID).Scan(&status); err != nil {
			return err
		}
		if status != "active" {
			return ErrRestricted
		}
		for _, o := range orders {
			var id int64
			err := tx.QueryRow(ctx, `INSERT INTO card_orders (user_id, client_key, idempotency_key, product_code, network, amount, fee, note, request_body)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) ON CONFLICT (user_id, client_key) DO NOTHING RETURNING id`,
				userID, o.ClientKey, o.IdempotencyKey, o.ProductCode, o.Network, o.Amount, o.Fee, o.Note, o.RequestBody).Scan(&id)
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO ledger_entries (user_id, kind, ref_no, available_delta, frozen_delta)
				SELECT user_id, 'freeze', 'CO' || id || '-F', -(amount + fee), amount + fee FROM card_orders WHERE id = $1`, id); err != nil {
				return err
			}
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

type DueOrder struct {
	ID             int64
	IdempotencyKey string
	RequestBody    string
	Attempts       int
}

// ClaimCardOrders 取出到期的订单，并先记下这次尝试和下次重查时间，进程中途退出也能接着查。
func (s *Store) ClaimCardOrders(ctx context.Context, limit int) ([]DueOrder, error) {
	rows, err := s.pool.Query(ctx, `UPDATE card_orders SET attempts = attempts + 1,
			next_attempt_at = now() + interval '1 second' * (60 + least(300, 5 * power(2, least(attempts, 6))))
		WHERE id IN (SELECT id FROM card_orders WHERE status = 'pending' AND next_attempt_at <= now()
			ORDER BY next_attempt_at LIMIT $1 FOR UPDATE SKIP LOCKED)
		RETURNING id, idempotency_key, request_body, attempts`, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[DueOrder])
}

// DeferCardOrder 登记仍在处理中的结果。
func (s *Store) DeferCardOrder(ctx context.Context, id int64, providerOrder, message string, after time.Duration) error {
	_, err := s.pool.Exec(ctx, `UPDATE card_orders SET provider_order = CASE WHEN $2 = '' THEN provider_order ELSE $2 END,
		message = $3, next_attempt_at = now() + interval '1 second' * $4 WHERE id = $1 AND status = 'pending'`,
		id, providerOrder, message, after.Seconds())
	return err
}

type IssuedCard struct {
	ProviderCardID                       int64
	BIN, Last4, Holder, Balance, OrderNo string
}

// CompleteCardOrder 登记卡片并把冻结的资金转为扣款；重复调用不会重复扣。
func (s *Store) CompleteCardOrder(ctx context.Context, id int64, c IssuedCard) error {
	return s.finishOrder(ctx, id, "success", c.OrderNo, "", func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO ledger_entries (user_id, kind, ref_no, available_delta)
			SELECT user_id, 'card_open', 'CO' || id, -(amount + fee) FROM card_orders WHERE id = $1`, id); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO cards (user_id, bin, last4, holder, balance, provider_card_id, product_code, network, note)
			SELECT user_id, $2, $3, $4, $5, $6, product_code, network, note FROM card_orders WHERE id = $1`,
			id, c.BIN, c.Last4, c.Holder, c.Balance, c.ProviderCardID)
		return err
	})
}

// FailCardOrder 解冻资金。只能在渠道明确失败时调用。
func (s *Store) FailCardOrder(ctx context.Context, id int64, orderNo, message string) error {
	return s.finishOrder(ctx, id, "failed", orderNo, message, nil)
}

func (s *Store) finishOrder(ctx context.Context, id int64, status, orderNo, message string, then func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE card_orders SET status = $2, provider_order = $3, message = $4 WHERE id = $1 AND status = 'pending'`,
			id, status, orderNo, message)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO ledger_entries (user_id, kind, ref_no, available_delta, frozen_delta)
			SELECT user_id, 'unfreeze', 'CO' || id || '-U', amount + fee, -(amount + fee) FROM card_orders WHERE id = $1`, id); err != nil {
			return err
		}
		if then != nil {
			return then(tx)
		}
		return nil
	})
}

type CardRow struct {
	ID        int64     `json:"id"`
	BIN       string    `json:"bin"`
	Last4     string    `json:"last4"`
	Holder    string    `json:"holder"`
	Status    string    `json:"status"`
	Balance   string    `json:"balance"`
	Network   string    `json:"network"`
	Note      string    `json:"note"`
	Managed   bool      `json:"managed"` // 是否已关联渠道，没有关联的不能操作
	CreatedAt time.Time `json:"createdAt"`
}

func (s *Store) Cards(ctx context.Context, userID int64) ([]CardRow, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, bin, last4, holder, status, balance::text, network, note, provider_card_id IS NOT NULL, created_at
		FROM cards WHERE user_id = $1 ORDER BY created_at DESC, id DESC`, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[CardRow])
}

type OrderRow struct {
	ID          int64     `json:"id"`
	ProductCode string    `json:"productCode"`
	Amount      string    `json:"amount"`
	Fee         string    `json:"fee"`
	Status      string    `json:"status"`
	Message     string    `json:"message"`
	CreatedAt   time.Time `json:"createdAt"`
}

// OpenOrders 返回处理中的订单和最近一天失败的订单。
func (s *Store) OpenOrders(ctx context.Context, userID int64) ([]OrderRow, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, product_code, amount::text, fee::text, status, CASE WHEN status = 'failed' THEN message ELSE '' END, created_at
		FROM card_orders WHERE user_id = $1 AND (status = 'pending' OR (status = 'failed' AND created_at > now() - interval '1 day'))
		ORDER BY id DESC LIMIT 50`, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[OrderRow])
}

// ProviderCardID 只返回属于该用户的卡。
func (s *Store) ProviderCardID(ctx context.Context, userID, cardID int64) (int64, error) {
	var id int64
	err := s.pool.QueryRow(ctx, `SELECT provider_card_id FROM cards
		WHERE id = $1 AND user_id = $2 AND status <> 'deleted' AND provider_card_id IS NOT NULL`, cardID, userID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	return id, err
}

func (s *Store) UpdateCard(ctx context.Context, providerID int64, status, balance string) error {
	_, err := s.pool.Exec(ctx, `UPDATE cards SET status = coalesce(nullif($2, ''), status), balance = coalesce(nullif($3, '')::numeric, balance)
		WHERE provider_card_id = $1 AND status <> 'deleted'`, providerID, status, balance)
	return err
}

type ProviderTransaction struct {
	ID, CardID                               int64
	Kind, Status, Amount, Currency, Merchant string
	At                                       time.Time
}

// UpsertTransaction 忽略不属于本站的卡。
func (s *Store) UpsertTransaction(ctx context.Context, t ProviderTransaction) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO card_transactions (card_id, provider_tx_id, kind, status, amount, currency, merchant, created_at)
		SELECT id, $2, $3, $4, abs($5::numeric), $6, $7, $8 FROM cards WHERE provider_card_id = $1
		ON CONFLICT (provider_tx_id) DO UPDATE SET kind = excluded.kind, status = excluded.status, amount = excluded.amount,
			currency = excluded.currency, merchant = excluded.merchant`,
		t.CardID, t.ID, t.Kind, t.Status, t.Amount, t.Currency, t.Merchant, t.At)
	return err
}

type Page[T any] struct {
	List  []T `json:"list"`
	Total int `json:"total"`
}

const PageSize = 20

type TransactionRow struct {
	ID        int64     `json:"id"`
	Card      string    `json:"card"`
	Kind      string    `json:"kind"`
	Status    string    `json:"status"`
	Amount    string    `json:"amount"`
	Fee       string    `json:"fee"`
	Currency  string    `json:"currency"`
	Merchant  string    `json:"merchant"`
	CreatedAt time.Time `json:"createdAt"`
}

func (s *Store) Transactions(ctx context.Context, userID int64, search string, page int) (Page[TransactionRow], error) {
	return paged[TransactionRow](ctx, s, `SELECT t.id, c.bin || '******' || c.last4, t.kind, t.status, t.amount::text, t.fee::text, t.currency, t.merchant, t.created_at`,
		`FROM card_transactions t JOIN cards c ON c.id = t.card_id
		 WHERE c.user_id = $1 AND ($2 = '' OR position(lower($2) IN lower(t.merchant)) > 0 OR c.last4 = $2 OR c.bin = $2)`,
		`ORDER BY t.created_at DESC, t.id DESC`, page, userID, strings.TrimSpace(search))
}

type LedgerRow struct {
	ID             int64     `json:"id"`
	Kind           string    `json:"kind"`
	RefNo          string    `json:"refNo"`
	AvailableDelta string    `json:"availableDelta"`
	FrozenDelta    string    `json:"frozenDelta"`
	Balance        string    `json:"balance"`
	CreatedAt      time.Time `json:"createdAt"`
}

func (s *Store) Ledger(ctx context.Context, userID int64, page int) (Page[LedgerRow], error) {
	return paged[LedgerRow](ctx, s, `SELECT id, kind, ref_no, available_delta::text, frozen_delta::text, balance::text, created_at`,
		`FROM (SELECT *, sum(available_delta) OVER (ORDER BY created_at, id) AS balance FROM ledger_entries WHERE user_id = $1) l`,
		`ORDER BY created_at DESC, id DESC`, page, userID)
}

func paged[T any](ctx context.Context, s *Store, sel, from, order string, page int, args ...any) (Page[T], error) {
	p := Page[T]{}
	if err := s.pool.QueryRow(ctx, `SELECT count(*) `+from, args...).Scan(&p.Total); err != nil {
		return p, err
	}
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`%s %s %s LIMIT %d OFFSET %d`, sel, from, order, PageSize, (page-1)*PageSize), args...)
	if err != nil {
		return p, err
	}
	p.List, err = pgx.CollectRows(rows, pgx.RowToStructByPos[T])
	return p, err
}
