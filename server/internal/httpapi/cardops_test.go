package httpapi

import (
	"context"
	"fmt"
	"net/http/httptest"
	"testing"

	"virtual-card-platform/server/internal/issuer"
	"virtual-card-platform/server/internal/store"
	"virtual-card-platform/server/internal/worker"
)

func TestCardOps(t *testing.T) {
	ctx := context.Background()
	pool, _ := setup(t)
	fake := &fakeIssuer{balance: "1000", ops: map[string]string{}, opKeys: map[string]bool{}}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	oc, err := issuer.New(srv.URL, "k", "s")
	if err != nil {
		t.Fatal(err)
	}
	db := store.New(pool)
	w := &worker.Cards{DB: db, Issuer: oc}
	h := New(db, Options{Issuer: oc, CardOpenFee: "0.30", RiskEnforce: true})
	a, b := &client{t: t, h: h}, &client{t: t, h: h}
	uid := int64(a.do("POST", "/api/auth/register", `{"email":"a@example.com","username":"a","password":"password1"}`, 201)["id"].(float64))
	b.do("POST", "/api/auth/register", `{"email":"b@example.com","username":"b","password":"password1"}`, 201)
	if err := db.Adjust(ctx, "a@example.com", "100", "T1"); err != nil {
		t.Fatal(err)
	}
	var card int64
	if err := pool.QueryRow(ctx, `INSERT INTO cards (user_id, bin, last4, holder, provider_card_id) VALUES ($1, '446619', '1234', 'T', 42) RETURNING id`, uid).Scan(&card); err != nil {
		t.Fatal(err)
	}
	n := 0
	submit := func(kind, amount string, want int) {
		t.Helper()
		n++
		a.do("POST", fmt.Sprintf("/api/cards/%d/ops", card), fmt.Sprintf(`{"key":"key-%016d","kind":"%s","amount":"%s"}`, n, kind, amount), want)
	}
	// 每次都按渠道给的回应处理一轮，再核对钱包余额和操作状态
	run := func(path, data, available, frozen, status string) {
		t.Helper()
		fake.mu.Lock()
		fake.ops[path] = data
		fake.mu.Unlock()
		if _, err := pool.Exec(ctx, `UPDATE card_ops SET next_attempt_at = now()`); err != nil {
			t.Fatal(err)
		}
		if err := w.Ops(ctx); err != nil {
			t.Fatal(err)
		}
		d := a.do("GET", "/api/dashboard", "", 200)
		op := a.do("GET", "/api/cards", "", 200)["ops"].([]any)[0].(map[string]any)
		if d["available"] != available || d["frozen"] != frozen || op["status"] != status {
			t.Fatalf("余额 %v / %v，状态 %v（%v）；期望 %s / %s，%s", d["available"], d["frozen"], op["status"], op["message"], available, frozen, status)
		}
	}
	const e500 = `!500{"code":1,"msg":"x","data":null}`
	const e400 = `!400{"code":11000,"msg":"invalid params","data":null}`

	// 充值
	submit("topup", "0", 400)
	submit("topup", "1.234", 400)
	submit("topup", "100.01", 402)
	b.do("POST", fmt.Sprintf("/api/cards/%d/ops", card), `{"key":"key-aaaaaaaaaaaaaaaa","kind":"delete"}`, 404)
	submit("topup", "30", 202)
	n--
	submit("topup", "30", 202) // 同一次提交重试，不重复扣
	submit("refund", "5", 409) // 有操作在处理
	run("rechargeCard", e500, "70.00", "30.00", "pending")
	run("rechargeCard", e400, "70.00", "30.00", "pending") // 受理过的重查报错，不能当失败
	run("rechargeCard", `{"order_no":"R1","status":"processing"}`, "70.00", "30.00", "pending")
	run("rechargeCard", `{"order_no":"R1","status":"success","fee_amount":"0.00000000"}`, "70.00", "0.00", "success")
	if len(fake.opKeys) != 1 {
		t.Fatalf("重查用了 %d 个幂等键", len(fake.opKeys))
	}
	if c := a.do("GET", "/api/cards", "", 200)["cards"].([]any)[0].(map[string]any); c["balance"] != "20.00" {
		t.Fatalf("充值后没有更新卡余额：%v", c["balance"])
	}
	submit("topup", "30", 202)
	run("rechargeCard", `{"order_no":"R2","status":"failed","operation_state":{"outcome":"pending","poll_after_seconds":15}}`, "40.00", "30.00", "pending")
	run("rechargeCard", `{"order_no":"R2","status":"refunded"}`, "70.00", "0.00", "failed")
	submit("topup", "30", 202)
	run("rechargeCard", e400, "70.00", "0.00", "failed")

	// 退款：卡余额 20，至少留 1
	submit("refund", "19.01", 400)
	submit("refund", "19", 202)
	run("refundCard", `{"order_no":"F1","status":"pending_confirm"}`, "70.00", "0.00", "pending")
	run("refundCard", `{"order_no":"F1","status":"success","credit_amount":"18.50","operation_state":{"outcome":"pending"}}`, "70.00", "0.00", "pending")
	run("refundCard", `{"order_no":"F1","status":"success","credit_amount":"18.50000000","operation_state":{"outcome":"success"}}`, "88.50", "0.00", "success")

	// 销卡：有未清算交易是明确失败；已注销但退款没核实要接着等
	submit("delete", "", 202)
	run("deleteCard", e500, "88.50", "0.00", "pending")
	run("deleteCard", `!400{"code":50016,"msg":"x","data":null,"decline_reason":"unsettled_transactions","decline_message":"卡片还有交易未清算"}`, "88.50", "0.00", "failed")
	submit("delete", "", 202)
	run("deleteCard", `!400{"code":50016,"msg":"x","data":null,"decline_reason":"closure_unconfirmed"}`, "88.50", "0.00", "pending")
	run("deleteCard", `{"card_id":42,"status":"DELETED","operation_state":{"outcome":"pending"}}`, "88.50", "0.00", "pending")

	// 退款率到 15%：之后的退款加收 5%；冻结的卡只能销卡
	if _, err := pool.Exec(ctx, `INSERT INTO card_transactions (card_id, amount, status, kind)
		SELECT $1, 1, 'settled', CASE WHEN g <= 50 THEN 'settlement' ELSE 'refund' END FROM generate_series(1, 58) g`, card); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE card_ops SET status = 'failed' WHERE status = 'pending'`); err != nil {
		t.Fatal(err)
	}
	if v := a.do("GET", "/api/cards", "", 200)["refundFeePercent"]; v != 5.0 {
		t.Fatalf("附加费 %v", v)
	}
	if err := db.UpdateCard(ctx, 42, "frozen", ""); err != nil {
		t.Fatal(err)
	}
	submit("refund", "5", 409)
	submit("delete", "", 202)
	run("deleteCard", `{"card_id":42,"status":"DELETED","refunded_amount":"10.00"}`, "98.00", "0.00", "success")
	n--
	submit("delete", "", 202) // 卡已经销了，重试同一次提交仍返回成功
	submit("delete", "", 404)
	if c := a.do("GET", "/api/cards", "", 200)["cards"].([]any)[0].(map[string]any); c["status"] != "deleted" || c["balance"] != "0.00" {
		t.Fatalf("销卡后 %v", c)
	}

	// 人工结束：退款类必须写明金额，重复结束会报错
	var id int64
	if err := pool.QueryRow(ctx, `INSERT INTO card_ops (user_id, card_id, kind, amount, client_key, idempotency_key, request_body)
		VALUES ($1, $2, 'refund', 5, 'manual', 'manual', '{}') RETURNING id`, uid, card).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if db.ResolveCardOp(ctx, id, true, "") == nil {
		t.Fatal("没写金额应当报错")
	}
	if err := db.ResolveCardOp(ctx, id, true, "4.50"); err != nil {
		t.Fatal(err)
	}
	if db.ResolveCardOp(ctx, id, true, "4.50") == nil {
		t.Fatal("重复结束应当报错")
	}
	if v, _ := db.Available(ctx, uid); v != "102.50" {
		t.Fatalf("人工结束后余额 %s", v)
	}
}
