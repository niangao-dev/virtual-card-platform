package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type RiskStats struct {
	UserID   int64 `json:"-"`
	Settled  int   `json:"settled"`
	Declined int   `json:"declined"`
	Refunds  int   `json:"refunds"`
}

const riskStatsSQL = `SELECT u.id,
		count(*) FILTER (WHERE t.status = 'settled' AND t.kind IN ('authorization', 'settlement')),
		count(*) FILTER (WHERE t.status = 'declined' AND t.kind IN ('authorization', 'settlement')),
		count(*) FILTER (WHERE t.status = 'settled' AND t.kind = 'refund')
	FROM users u LEFT JOIN cards c ON c.user_id = u.id LEFT JOIN card_transactions t ON t.card_id = c.id AND t.created_at >= u.risk_since `

func (s *Store) RiskStats(ctx context.Context, userID int64) (RiskStats, error) {
	var r RiskStats
	err := s.pool.QueryRow(ctx, riskStatsSQL+`WHERE u.id = $1 GROUP BY u.id`, userID).Scan(&r.UserID, &r.Settled, &r.Declined, &r.Refunds)
	return r, err
}

func (s *Store) AllRiskStats(ctx context.Context) ([]RiskStats, error) {
	rows, err := s.pool.Query(ctx, riskStatsSQL+`WHERE u.status <> 'banned' GROUP BY u.id HAVING count(t.id) > 0`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[RiskStats])
}

type RiskEvent struct {
	ID        int64     `json:"id"`
	Action    string    `json:"action"`
	Reason    string    `json:"reason"`
	Seized    string    `json:"seized"`
	CreatedAt time.Time `json:"createdAt"`
}

func (s *Store) RiskEvents(ctx context.Context, userID int64) ([]RiskEvent, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, action, reason, seized::text, created_at FROM risk_events WHERE user_id = $1 ORDER BY id DESC LIMIT 100`, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[RiskEvent])
}

// Punish 限制或封禁账户。封禁会登出用户并没收可用余额，数额记在事件里，解封时原数退回。
func (s *Store) Punish(ctx context.Context, userID int64, action, reason string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var status string
		if err := tx.QueryRow(ctx, `SELECT status FROM users WHERE id = $1 FOR UPDATE`, userID).Scan(&status); err != nil {
			return err
		}
		if status == "banned" || (action == "restrict" && status == "restricted") {
			return nil
		}
		if action == "restrict" {
			if _, err := tx.Exec(ctx, `UPDATE users SET status = 'restricted' WHERE id = $1`, userID); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `INSERT INTO risk_events (user_id, action, reason) VALUES ($1, 'restrict', $2)`, userID, reason)
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET status = 'banned' WHERE id = $1`, userID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, userID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `WITH e AS (INSERT INTO risk_events (user_id, action, reason, seized)
				SELECT $1, 'ban', $2, greatest(coalesce(sum(available_delta), 0), 0) FROM ledger_entries WHERE user_id = $1 RETURNING id, seized)
			INSERT INTO ledger_entries (user_id, kind, ref_no, available_delta) SELECT $1, 'risk_seize', 'RS' || id, -seized FROM e WHERE seized > 0`, userID, reason)
		return err
	})
}

// Unban 恢复账户并退回最近一次封禁没收的余额。
func (s *Store) Unban(ctx context.Context, email string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var id int64
		var status string
		err := tx.QueryRow(ctx, `SELECT id, status FROM users WHERE lower(email) = lower($1) FOR UPDATE`, email).Scan(&id, &status)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if status == "active" {
			return errors.New("账户本来就是正常状态")
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET status = 'active', risk_since = now() WHERE id = $1`, id); err != nil {
			return err
		}
		if status == "banned" {
			if _, err := tx.Exec(ctx, `INSERT INTO ledger_entries (user_id, kind, ref_no, available_delta)
				SELECT user_id, 'risk_return', 'RR' || id, seized FROM (SELECT * FROM risk_events WHERE user_id = $1 AND action = 'ban' ORDER BY id DESC LIMIT 1) e
				WHERE seized > 0`, id); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `INSERT INTO risk_events (user_id, action, reason) VALUES ($1, 'unban', '管理员解除')`, id)
		return err
	})
}

// Adjust 人工加减余额，不允许减成负数。
func (s *Store) Adjust(ctx context.Context, email, amount, ref string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var id int64
		err := tx.QueryRow(ctx, `SELECT id FROM users WHERE lower(email) = lower($1) FOR UPDATE`, email).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO ledger_entries (user_id, kind, ref_no, available_delta) VALUES ($1, 'adjustment', $2, $3)`, id, ref, amount); err != nil {
			return err
		}
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT sum(available_delta) >= 0 FROM ledger_entries WHERE user_id = $1`, id).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrInsufficient
		}
		return nil
	})
}

type Announcement struct {
	ID        int64     `json:"id"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	Unread    bool      `json:"unread"`
	CreatedAt time.Time `json:"createdAt"`
}

func (s *Store) Announcements(ctx context.Context, userID int64) ([]Announcement, error) {
	rows, err := s.pool.Query(ctx, `SELECT a.id, a.title, a.body, a.id > u.announcement_read_id, a.created_at
		FROM announcements a, users u WHERE u.id = $1 ORDER BY a.id DESC LIMIT 20`, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Announcement])
}

func (s *Store) ReadAnnouncements(ctx context.Context, userID, upTo int64) error {
	_, err := s.pool.Exec(ctx, `UPDATE users SET announcement_read_id = greatest(announcement_read_id,
		least($2, (SELECT coalesce(max(id), 0) FROM announcements))) WHERE id = $1`, userID, upTo)
	return err
}

func (s *Store) Announce(ctx context.Context, title, body string) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO announcements (title, body) VALUES ($1, $2)`, title, body)
	return err
}

func (s *Store) Available(ctx context.Context, userID int64) (string, error) {
	var v string
	err := s.pool.QueryRow(ctx, `SELECT coalesce(sum(available_delta), 0)::numeric(20,2)::text FROM ledger_entries WHERE user_id = $1`, userID).Scan(&v)
	return v, err
}
