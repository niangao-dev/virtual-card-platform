package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// 金额一律由数据库算好并转成字符串，不经过浮点数。
type Dashboard struct {
	Available     string     `json:"available"`
	Frozen        string     `json:"frozen"`
	CardBalance   string     `json:"cardBalance"`
	TotalDeposit  string     `json:"totalDeposit"`
	TotalSpend    string     `json:"totalSpend"`
	TotalFee      string     `json:"totalFee"`
	CardsActive   int        `json:"cardsActive"`
	CardsTotal    int        `json:"cardsTotal"`
	HealthAll     Health     `json:"healthAll"`
	HealthMonth   Health     `json:"healthMonth"`
	Recent        []Activity `json:"recent"`
	Trend         []TrendDay `json:"trend"`
	LatestCard    *Card      `json:"latestCard"`
	InvitedPeople int        `json:"invitedPeople"`
}

type Health struct {
	CardsOpened  int `json:"cardsOpened"`
	Transactions int `json:"transactions"`
	Settled      int `json:"settled"`
	Declined     int `json:"declined"`
	Pending      int `json:"pending"`
}

type Activity struct {
	ID        int64     `json:"id"`
	Kind      string    `json:"kind"`
	Amount    string    `json:"amount"`
	CreatedAt time.Time `json:"createdAt"`
}

type TrendDay struct {
	Day     string `json:"day"`
	Income  string `json:"income"`
	Expense string `json:"expense"`
}

type Card struct {
	ID     int64  `json:"id"`
	BIN    string `json:"bin"`
	Last4  string `json:"last4"`
	Holder string `json:"holder"`
	Status string `json:"status"`
}

func (s *Store) Dashboard(ctx context.Context, userID int64) (Dashboard, error) {
	var d Dashboard
	// 同一个快照里读完，各处数字才对得上。
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT
				coalesce(sum(available_delta), 0)::numeric(20,2)::text,
				coalesce(sum(frozen_delta), 0)::numeric(20,2)::text,
				coalesce(sum(available_delta) FILTER (WHERE kind = 'deposit'), 0)::numeric(20,2)::text
			FROM ledger_entries WHERE user_id = $1`, userID).Scan(&d.Available, &d.Frozen, &d.TotalDeposit); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT coalesce(sum(balance), 0)::numeric(20,2)::text,
				count(*) FILTER (WHERE status = 'active'), count(*)
			FROM cards WHERE user_id = $1 AND status <> 'deleted'`, userID).Scan(&d.CardBalance, &d.CardsActive, &d.CardsTotal); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT coalesce(sum(t.amount + t.fee), 0)::numeric(20,2)::text, coalesce(sum(t.fee), 0)::numeric(20,2)::text
			FROM card_transactions t JOIN cards c ON c.id = t.card_id
			WHERE c.user_id = $1 AND t.status = 'settled' AND t.kind = 'settlement'`, userID).Scan(&d.TotalSpend, &d.TotalFee); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM users WHERE invited_by = $1`, userID).Scan(&d.InvitedPeople); err != nil {
			return err
		}
		for _, h := range []struct {
			dst   *Health
			month bool
		}{{&d.HealthAll, false}, {&d.HealthMonth, true}} {
			if err := tx.QueryRow(ctx, `WITH since AS (
					SELECT CASE WHEN $2 THEN date_trunc('month', now() AT TIME ZONE 'Asia/Shanghai') AT TIME ZONE 'Asia/Shanghai'
						ELSE '-infinity'::timestamptz END AS t)
				SELECT (SELECT count(*) FROM cards, since WHERE user_id = $1 AND created_at >= since.t),
					count(*), count(*) FILTER (WHERE x.status = 'settled' AND x.kind IN ('authorization', 'settlement')),
					count(*) FILTER (WHERE x.status = 'declined' AND x.kind IN ('authorization', 'settlement')), count(*) FILTER (WHERE x.status = 'pending')
				FROM card_transactions x JOIN cards c ON c.id = x.card_id, since
				WHERE c.user_id = $1 AND x.created_at >= since.t`, userID, h.month).
				Scan(&h.dst.CardsOpened, &h.dst.Transactions, &h.dst.Settled, &h.dst.Declined, &h.dst.Pending); err != nil {
				return err
			}
		}

		rows, err := tx.Query(ctx, `SELECT id, kind, available_delta::text, created_at FROM ledger_entries
			WHERE user_id = $1 ORDER BY created_at DESC, id DESC LIMIT 5`, userID)
		if err != nil {
			return err
		}
		if d.Recent, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Activity]); err != nil {
			return err
		}
		// 北京时间最近 30 天，没有流水的日子补零。
		rows, err = tx.Query(ctx, `SELECT to_char(g.day, 'YYYY-MM-DD'),
				coalesce(sum(l.available_delta) FILTER (WHERE l.available_delta > 0), 0)::numeric(20,2)::text,
				coalesce(-sum(l.available_delta) FILTER (WHERE l.available_delta < 0), 0)::numeric(20,2)::text
			FROM generate_series(date_trunc('day', now() AT TIME ZONE 'Asia/Shanghai') - interval '29 days', date_trunc('day', now() AT TIME ZONE 'Asia/Shanghai'), interval '1 day') AS g(day)
			LEFT JOIN ledger_entries l ON l.user_id = $1 AND l.kind NOT IN ('freeze', 'unfreeze')
				AND l.created_at >= g.day AT TIME ZONE 'Asia/Shanghai'
				AND l.created_at < (g.day + interval '1 day') AT TIME ZONE 'Asia/Shanghai'
			GROUP BY g.day ORDER BY g.day`, userID)
		if err != nil {
			return err
		}
		if d.Trend, err = pgx.CollectRows(rows, pgx.RowToStructByPos[TrendDay]); err != nil {
			return err
		}
		rows, err = tx.Query(ctx, `SELECT id, bin, last4, holder, status FROM cards
			WHERE user_id = $1 AND status <> 'deleted' ORDER BY created_at DESC, id DESC LIMIT 1`, userID)
		if err != nil {
			return err
		}
		cards, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Card])
		if len(cards) > 0 {
			d.LatestCard = &cards[0]
		}
		return err
	})
	return d, err
}
