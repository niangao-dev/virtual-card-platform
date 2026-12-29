package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNotFound      = errors.New("记录不存在")
	ErrEmailTaken    = errors.New("邮箱已注册")
	ErrInviteInvalid = errors.New("邀请码无效")
)

type Store struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) *Store { return &Store{pool} }

func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

type User struct {
	ID         int64  `json:"id"`
	Email      string `json:"email"`
	Username   string `json:"username"`
	InviteCode string `json:"inviteCode"`
	Status     string `json:"status"`
}

type NewUser struct {
	Email, Username, PasswordHash, InviteCode string
	// InvitedBy 是邀请人的邀请码，可以为空。
	InvitedBy string
}

func (s *Store) CreateUser(ctx context.Context, n NewUser) (User, error) {
	u := User{Email: n.Email, Username: n.Username, InviteCode: n.InviteCode, Status: "active"}
	var inviter *int64
	if n.InvitedBy != "" {
		err := s.pool.QueryRow(ctx, `SELECT id FROM users WHERE invite_code = $1`, n.InvitedBy).Scan(&inviter)
		if errors.Is(err, pgx.ErrNoRows) {
			return u, ErrInviteInvalid
		}
		if err != nil {
			return u, err
		}
	}
	err := s.pool.QueryRow(ctx, `INSERT INTO users (email, username, password_hash, invite_code, invited_by)
		VALUES ($1, $2, $3, $4, $5) RETURNING id`, n.Email, n.Username, n.PasswordHash, n.InviteCode, inviter).Scan(&u.ID)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.ConstraintName == "users_email_key" {
		return u, ErrEmailTaken
	}
	return u, err
}

func (s *Store) UserByEmail(ctx context.Context, email string) (User, string, error) {
	var u User
	var hash string
	err := s.pool.QueryRow(ctx, `SELECT id, email, username, invite_code, status, password_hash FROM users WHERE lower(email) = lower($1)`, email).
		Scan(&u.ID, &u.Email, &u.Username, &u.InviteCode, &u.Status, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	return u, hash, err
}

func (s *Store) CreateSession(ctx context.Context, tokenHash []byte, userID int64, expires time.Time) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1 AND expires_at < now()`, userID); err != nil {
		return err
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO sessions (token_hash, user_id, expires_at) VALUES ($1, $2, $3)`, tokenHash, userID, expires)
	return err
}

func (s *Store) DeleteSession(ctx context.Context, tokenHash []byte) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE token_hash = $1`, tokenHash)
	return err
}

func (s *Store) UserBySession(ctx context.Context, tokenHash []byte) (User, error) {
	var u User
	err := s.pool.QueryRow(ctx, `SELECT u.id, u.email, u.username, u.invite_code, u.status
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $1 AND s.expires_at > now()`, tokenHash).
		Scan(&u.ID, &u.Email, &u.Username, &u.InviteCode, &u.Status)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	return u, err
}
