package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"virtual-card-platform/server/internal/store"
)

type client struct {
	t      *testing.T
	h      http.Handler
	cookie *http.Cookie
}

func (c *client) do(method, path, body string, want int) map[string]any {
	c.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if c.cookie != nil {
		req.AddCookie(c.cookie)
	}
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	if rec.Code != want {
		c.t.Fatalf("%s %s：状态码 %d，期望 %d：%s", method, path, rec.Code, want, rec.Body)
	}
	for _, ck := range rec.Result().Cookies() {
		c.cookie = ck
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		c.t.Fatal(err)
	}
	return out
}

func setup(t *testing.T) (*pgxpool.Pool, http.Handler) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("没有设置 TEST_DATABASE_URL")
	}
	db, err := store.Open(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if !strings.HasSuffix(db.Config().ConnConfig.Database, "_test") {
		t.Fatal("测试库名必须以 _test 结尾")
	}
	if _, err := db.Exec(context.Background(), `TRUNCATE users, announcements, chain_cursors RESTART IDENTITY CASCADE`); err != nil {
		t.Fatal(err)
	}
	return db, New(store.New(db), Options{CardOpenFee: "0.30"})
}

func TestAuthFlow(t *testing.T) {
	_, h := setup(t)
	a := &client{t: t, h: h}
	a.do("GET", "/healthz", "", 200)
	a.do("GET", "/api/nope", "", 404)
	a.do("GET", "/api/dashboard", "", 401)
	a.do("POST", "/api/auth/register", `{"email":"bad","username":"a","password":"password1"}`, 400)
	a.do("POST", "/api/auth/register", `{"email":"a@example.com","username":"a","password":"short"}`, 400)
	u := a.do("POST", "/api/auth/register", `{"email":"a@example.com","username":"甲","password":"password1"}`, 201)
	if !a.cookie.HttpOnly {
		t.Fatal("会话 Cookie 必须是 HttpOnly")
	}
	a.do("GET", "/api/me", "", 200)

	b := &client{t: t, h: h}
	b.do("POST", "/api/auth/register", `{"email":"A@example.com","username":"b","password":"password1"}`, 409)
	b.do("POST", "/api/auth/register", `{"email":"b@example.com","username":"b","password":"password1","invite":"NOPE"}`, 400)
	b.do("POST", "/api/auth/register", `{"email":"b@example.com","username":"b","password":"password1","invite":"`+u["inviteCode"].(string)+`"}`, 201)
	if n := a.do("GET", "/api/dashboard", "", 200)["invitedPeople"]; n != 1.0 {
		t.Fatalf("邀请人数 %v，期望 1", n)
	}

	old := *a.cookie
	a.do("POST", "/api/auth/logout", "", 200)
	a.cookie = &old
	a.do("GET", "/api/me", "", 401)
	a.do("POST", "/api/auth/login", `{"email":"a@example.com","password":"wrong-password"}`, 401)
	a.do("POST", "/api/auth/login", `{"email":"none@example.com","password":"password1"}`, 401)
	a.do("POST", "/api/auth/login", `{"email":"A@example.com","password":"password1"}`, 200)
	a.do("GET", "/api/me", "", 200)
}

func TestCrossSiteWriteRejected(t *testing.T) {
	_, h := setup(t)
	req := httptest.NewRequest("POST", "/api/auth/logout", nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("状态码 %d，期望 403", rec.Code)
	}
}

func TestDashboardTotals(t *testing.T) {
	db, h := setup(t)
	a, b := &client{t: t, h: h}, &client{t: t, h: h}
	id := int64(a.do("POST", "/api/auth/register", `{"email":"a@example.com","username":"a","password":"password1"}`, 201)["id"].(float64))
	b.do("POST", "/api/auth/register", `{"email":"b@example.com","username":"b","password":"password1"}`, 201)
	if _, err := db.Exec(context.Background(), `
		WITH l AS (INSERT INTO ledger_entries (user_id, kind, ref_no, available_delta, frozen_delta, created_at) VALUES
			($1, 'deposit', 'D1', 202.10, 0, now()), ($1, 'card_open', 'C1', -100.20, 0, now()),
			($1, 'freeze', 'F1', -20, 20, now()), ($1, 'deposit', 'D0', 5, 0, now() - interval '60 days')),
		c AS (INSERT INTO cards (user_id, bin, last4, holder, balance) VALUES ($1, '411111', '1111', 'TEST', 30.05) RETURNING id)
		INSERT INTO card_transactions (card_id, amount, fee, status, created_at)
			SELECT id, v.a, v.f, v.s, now() - v.ago FROM c, (VALUES (10.10, 0.20, 'settled', interval '0'), (5, 0, 'declined', interval '0'), (7, 0, 'settled', interval '60 days')) v(a, f, s, ago)`, id); err != nil {
		t.Fatal(err)
	}
	d := a.do("GET", "/api/dashboard", "", 200)
	for k, want := range map[string]any{
		"available": "86.90", "frozen": "20.00", "totalDeposit": "207.10",
		"cardBalance": "30.05", "totalSpend": "17.30", "totalFee": "0.20", "cardsActive": 1.0,
	} {
		if d[k] != want {
			t.Errorf("%s = %v，期望 %v", k, d[k], want)
		}
	}
	if n := d["healthAll"].(map[string]any)["transactions"]; n != 3.0 {
		t.Errorf("累计交易 %v，期望 3", n)
	}
	if n := d["healthMonth"].(map[string]any)["transactions"]; n != 2.0 {
		t.Errorf("本月交易 %v，期望 2", n)
	}
	trend := d["trend"].([]any)
	today := trend[len(trend)-1].(map[string]any)
	if len(trend) != 30 || today["income"] != "202.10" || today["expense"] != "100.20" {
		t.Errorf("趋势 %d 天，今天 %v", len(trend), today)
	}
	if other := b.do("GET", "/api/dashboard", "", 200); other["available"] != "0.00" || other["latestCard"] != nil {
		t.Errorf("看到了别人的数据：%v", other)
	}
}

// 趋势按北京时间零点分天，不受数据库时区影响。
func TestTrendDayBoundary(t *testing.T) {
	db, h := setup(t)
	a := &client{t: t, h: h}
	id := int64(a.do("POST", "/api/auth/register", `{"email":"a@example.com","username":"a","password":"password1"}`, 201)["id"].(float64))
	if _, err := db.Exec(context.Background(), `WITH d AS (SELECT date_trunc('day', now() AT TIME ZONE 'Asia/Shanghai') AT TIME ZONE 'Asia/Shanghai' AS t)
		INSERT INTO ledger_entries (user_id, kind, ref_no, available_delta, created_at)
		SELECT $1::bigint, 'deposit', 'A', 1, t FROM d UNION ALL SELECT $1, 'deposit', 'B', 2, t - interval '1 second' FROM d`, id); err != nil {
		t.Fatal(err)
	}
	trend := a.do("GET", "/api/dashboard", "", 200)["trend"].([]any)
	n := len(trend)
	if today, before := trend[n-1].(map[string]any)["income"], trend[n-2].(map[string]any)["income"]; n != 30 || today != "1.00" || before != "2.00" {
		t.Fatalf("今天 %v，昨天 %v，期望 1.00 和 2.00", today, before)
	}
}
