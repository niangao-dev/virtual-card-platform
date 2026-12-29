package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"virtual-card-platform/server/internal/issuer"
	"virtual-card-platform/server/internal/store"
	"virtual-card-platform/server/internal/wallet"
	"virtual-card-platform/server/internal/worker"
)

// fakeIssuer 按文档模拟渠道；create 决定 createCard 的回应。
type fakeIssuer struct {
	mu      sync.Mutex
	create  string
	status  int
	keys    []string
	bodies  []string
	balance string
	ops     map[string]string // 接口名到 data，或以 ! 开头的“状态码 完整回应”
	opKeys  map[string]bool
}

func (f *fakeIssuer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	reply := func(data string) { fmt.Fprintf(w, `{"code":0,"msg":"ok","data":%s}`, data) }
	switch strings.TrimPrefix(r.URL.Path, "/api/open/v1/") {
	case "getProductCode":
		reply(`{"list":[{"product_code":"OC446619","bin":"446619","network":"VISA","issuing_area":"USA","remaining_open_card_num":9,"open_card_inventory_mode":"tracked","min_initial_amount":"20.00"}]}`)
	case "getAccountBalance":
		reply(`{"available_balance":"` + f.balance + `"}`)
	case "createCard":
		f.keys, f.bodies = append(f.keys, r.Header.Get("Idempotency-Key")), append(f.bodies, string(body))
		if f.status != 0 {
			w.WriteHeader(f.status)
			fmt.Fprint(w, `{"code":11000,"msg":"invalid params","data":null}`)
			return
		}
		reply(f.create)
	case "cardDetail":
		if strings.Contains(string(body), `"reveal_sensitive":true`) {
			reply(`{"card_id":42,"card_number":"4466190000001234","cvv":"123","expire":"08/29","first_name":"Ada","last_name":"L"}`)
			return
		}
		reply(`{"card_id":42,"bin":"446619","card_number_masked":"446619******1234","status":"ACTIVE","available_amount":"20.00","min_retained_balance":"1.00","first_name":"Ada","last_name":"L"}`)
	case "rechargeCard", "refundCard", "deleteCard":
		if !strings.Contains(r.Header.Get("Accept"), "issuer-card-state=1") {
			panic("缺少处理阶段请求头")
		}
		f.opKeys[r.Header.Get("Idempotency-Key")] = true
		data := f.ops[r.URL.Path[len("/api/open/v1/"):]]
		if strings.HasPrefix(data, "!") {
			code, _ := strconv.Atoi(data[1:4])
			w.WriteHeader(code)
			fmt.Fprint(w, data[4:])
			return
		}
		reply(data)
	case "freezeCard":
		reply(`{"card_id":42,"status":"CANCELLED"}`)
	case "getCardList":
		reply(`{"list":[{"card_id":42,"status":"ACTIVE","available_amount":"7.50"},{"card_id":99,"status":"ACTIVE","available_amount":"1"}],"total":2}`)
	case "cardTransaction":
		reply(`{"list":[{"transaction_id":901,"card_id":42,"type":"Settlement","status":"COMPLETE","settle_amount":"-12.50","settle_currency":"USD","merchant_name":"EXAMPLE STORE","auth_time":"2026-12-20T02:58:00Z"},
			{"transaction_id":902,"card_id":99,"type":"Settlement","status":"COMPLETE","settle_amount":"5","auth_time":"2026-12-20T02:58:00Z"}],"total":2}`)
	}
}

const pendingOrder = `{"order_no":"OC-1","status":"pending_confirm","completed":false,"retry_after_seconds":5}`

func TestCardOrders(t *testing.T) {
	ctx := context.Background()
	pool, _ := setup(t)
	fake := &fakeIssuer{balance: "1000", create: pendingOrder}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	oc, err := issuer.New(srv.URL, "k", "s")
	if err != nil {
		t.Fatal(err)
	}
	db := store.New(pool)
	w := &worker.Cards{DB: db, Issuer: oc}
	h := New(db, Options{Issuer: oc, CardOpenFee: "0.30"})
	a, b := &client{t: t, h: h}, &client{t: t, h: h}
	a.do("POST", "/api/auth/register", `{"email":"a@example.com","username":"a","password":"password1"}`, 201)
	b.do("POST", "/api/auth/register", `{"email":"b@example.com","username":"b","password":"password1"}`, 201)
	run := func() {
		t.Helper()
		if _, err := pool.Exec(ctx, `UPDATE card_orders SET next_attempt_at = now()`); err != nil {
			t.Fatal(err)
		}
		if err := w.Orders(ctx); err != nil {
			t.Fatal(err)
		}
	}
	balance := func(available, frozen string) {
		t.Helper()
		if d := a.do("GET", "/api/dashboard", "", 200); d["available"] != available || d["frozen"] != frozen {
			t.Fatalf("余额 %v / %v，期望 %s / %s", d["available"], d["frozen"], available, frozen)
		}
	}
	order := func(key, amount string, n, want int) {
		t.Helper()
		a.do("POST", "/api/cards", fmt.Sprintf(`{"key":"%s","product":"OC446619","amount":"%s","quantity":%d}`, key, amount, n), want)
	}

	order("key-aaaaaaaaaaaaaaaa", "20", 1, 402)
	if err := db.Adjust(ctx, "a@example.com", "50", "T1"); err != nil {
		t.Fatal(err)
	}
	order("key-aaaaaaaaaaaaaaaa", "19.99", 1, 400)
	order("key-aaaaaaaaaaaaaaaa", "20", 3, 402) // 整批不够就一张也不开
	balance("50.00", "0.00")
	order("key-aaaaaaaaaaaaaaaa", "20", 1, 202)
	order("key-aaaaaaaaaaaaaaaa", "20", 1, 202) // 重复点击不重复扣
	balance("29.70", "20.30")

	run()
	fake.status = 500
	run()
	fake.status = 400 // 已经受理过的订单，重查时报错不能当成失败
	run()
	balance("29.70", "20.30")
	fake.status, fake.create = 0, `{"order_no":"OC-1","status":"success","card_id":42,"completed":true}`
	run()
	run()
	balance("29.70", "0.00")
	if len(fake.keys) != 4 {
		t.Fatalf("请求了 %d 次，期望 4 次", len(fake.keys))
	}
	for i := range fake.keys {
		if fake.keys[i] != fake.keys[0] || fake.bodies[i] != fake.bodies[0] || fake.keys[i] == "" {
			t.Fatal("重查时幂等键或请求体变了")
		}
	}

	if err := w.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	cards := a.do("GET", "/api/cards", "", 200)["cards"].([]any)
	card := cards[0].(map[string]any)
	if len(cards) != 1 || card["balance"] != "7.50" || card["last4"] != "1234" {
		t.Fatalf("卡片不对：%v", cards)
	}
	tx := a.do("GET", "/api/transactions?q=example", "", 200)
	if tx["total"] != 1.0 || tx["list"].([]any)[0].(map[string]any)["amount"] != "12.50" {
		t.Fatalf("交易不对：%v", tx)
	}
	path := fmt.Sprintf("/api/cards/%v", card["id"])
	b.do("POST", path+"/reveal", `{}`, 404)
	b.do("POST", path+"/freeze", `{"frozen":true}`, 404)
	if a.do("POST", path+"/reveal", `{}`, 200)["cvv"] != "123" {
		t.Fatal("没有返回卡资料")
	}
	a.do("POST", path+"/freeze", `{"frozen":true}`, 200)

	// 明确失败和首次就被拒的订单都要退回资金
	fake.create = `{"order_no":"OC-2","status":"refunded","completed":true}`
	order("key-bbbbbbbbbbbbbbbb", "20", 1, 202)
	run()
	balance("29.70", "0.00")
	fake.status = 400
	order("key-cccccccccccccccc", "20", 1, 202)
	run()
	balance("29.70", "0.00")

	fake.status, fake.balance = 0, "5"
	order("key-dddddddddddddddd", "20", 1, 503)
	balance("29.70", "0.00")
}

func TestBanAndUnban(t *testing.T) {
	ctx := context.Background()
	pool, h := setup(t)
	db := store.New(pool)
	a := &client{t: t, h: h}
	id := int64(a.do("POST", "/api/auth/register", `{"email":"a@example.com","username":"a","password":"password1"}`, 201)["id"].(float64))
	if err := db.Adjust(ctx, "a@example.com", "50", "T1"); err != nil {
		t.Fatal(err)
	}
	add := func(status string, n int) {
		if _, err := pool.Exec(ctx, `INSERT INTO card_transactions (card_id, amount, status) SELECT c.id, 1, $2 FROM cards c, generate_series(1, $3) WHERE c.user_id = $1`, id, status, n); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO cards (user_id, bin, last4, holder) VALUES ($1, '411111', '1111', 'T')`, id); err != nil {
		t.Fatal(err)
	}
	check := worker.Risk(db)
	add("declined", 49) // 样本不足 50 笔不处置
	if err := check(ctx); err != nil {
		t.Fatal(err)
	}
	a.do("GET", "/api/me", "", 200)
	add("declined", 1)
	if err := check(ctx); err != nil {
		t.Fatal(err)
	}
	a.do("GET", "/api/me", "", 401)
	a.do("POST", "/api/auth/login", `{"email":"a@example.com","password":"password1"}`, 403)
	if v, _ := db.Available(ctx, id); v != "0.00" {
		t.Fatalf("封禁后余额 %s", v)
	}
	if err := db.Unban(ctx, "a@example.com"); err != nil {
		t.Fatal(err)
	}
	if err := check(ctx); err != nil { // 旧交易不再触发封禁
		t.Fatal(err)
	}
	a.do("POST", "/api/auth/login", `{"email":"a@example.com","password":"password1"}`, 200)
	if v := a.do("GET", "/api/me", "", 200)["available"]; v != "50.00" {
		t.Fatalf("解封后余额 %v", v)
	}
}

func TestDeposits(t *testing.T) {
	ctx := context.Background()
	pool, _ := setup(t)
	db := store.New(pool)
	xpub, err := wallet.XPub("test test test test test test test test test test test junk")
	if err != nil {
		t.Fatal(err)
	}
	d, err := wallet.New(xpub)
	if err != nil {
		t.Fatal(err)
	}
	head, chainID := int64(1000), "0x38"
	type entry struct {
		block int64
		log   map[string]any
	}
	var logs []entry
	rpc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Method string
			Params []json.RawMessage
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		var out any
		switch in.Method {
		case "eth_chainId":
			out = chainID
		case "eth_call":
			out = "0x12"
		case "eth_blockNumber":
			out = fmt.Sprintf("0x%x", head)
		case "eth_getLogs":
			var q struct{ FromBlock, ToBlock string }
			_ = json.Unmarshal(in.Params[0], &q)
			var from, to int64
			fmt.Sscanf(q.FromBlock, "0x%x", &from)
			fmt.Sscanf(q.ToBlock, "0x%x", &to)
			list := []any{}
			for _, l := range logs {
				if l.block >= from && l.block <= to {
					list = append(list, l.log)
				}
			}
			out = list
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"result": out})
	}))
	defer rpc.Close()

	chain := worker.BSC(rpc.URL)
	a := &client{t: t, h: New(db, Options{Wallet: d, Chains: []worker.Chain{chain}, DepositMin: "50", DepositFeePercent: "0.4"})}
	a.do("POST", "/api/auth/register", `{"email":"a@example.com","username":"a","password":"password1"}`, 201)
	addr := a.do("GET", "/api/deposit", "", 200)["address"].(string)
	if addr != "0x70997970C51812dc3A010C7d01b50e0d17dc79C8" {
		t.Fatalf("充值地址 %s", addr)
	}
	pay := func(block int64, contract, units string) {
		logs = append(logs, entry{block, map[string]any{"address": contract, "data": "0x" + units, "logIndex": "0x1", "blockNumber": fmt.Sprintf("0x%x", block),
			"transactionHash": fmt.Sprintf("0x%064x", block),
			"topics":          []string{"0xddf252ad1be2c89b69c2b068fc378daa952ba7f163c4a11628f55a4df523b3ef", "0x" + strings.Repeat("0", 64), "0x" + strings.Repeat("0", 24) + strings.ToLower(addr[2:])}}})
	}
	s := &worker.Deposits{DB: db, Chain: chain, Rule: store.DepositRule{Min: "50", FeePercent: "0.4"}}
	scan := func(want string) {
		t.Helper()
		if err := s.Scan(ctx); err != nil {
			t.Fatal(err)
		}
		if v := a.do("GET", "/api/me", "", 200)["available"]; v != want {
			t.Fatalf("余额 %v，期望 %s", v, want)
		}
	}
	scan("0.00")
	pay(1001, chain.Contract, "1a055690d9db80000")                               // 30 USDT
	pay(1002, "0x0000000000000000000000000000000000000bad", "1a055690d9db80000") // 假币
	head = 1010
	scan("0.00") // 确认数不够
	head = 1020
	scan("0.00") // 已确认，但不到 50
	pay(1030, chain.Contract, "1a055690d9db80000")
	head = 2000
	scan("59.76") // 60 扣 0.4%
	if _, err := pool.Exec(ctx, `UPDATE chain_cursors SET next_block = 1000`); err != nil {
		t.Fatal(err)
	}
	scan("59.76") // 重扫不重复入账

	chainID = "0x1"
	if err := (&worker.Deposits{DB: db, Chain: chain}).Scan(ctx); err == nil {
		t.Fatal("连错链时应当报错")
	}
}

func TestAnnouncements(t *testing.T) {
	pool, h := setup(t)
	db := store.New(pool)
	a := &client{t: t, h: h}
	a.do("POST", "/api/auth/register", `{"email":"a@example.com","username":"a","password":"password1"}`, 201)
	if err := db.Announce(context.Background(), "标题", "正文"); err != nil {
		t.Fatal(err)
	}
	a.do("POST", "/api/announcements/read", `{"id":999}`, 200)
	list, err := db.Announcements(context.Background(), 1)
	if err != nil || len(list) != 1 || list[0].Unread {
		t.Fatalf("公告 %v %v", list, err)
	}
	if err := db.Announce(context.Background(), "第二条", "正文"); err != nil {
		t.Fatal(err)
	}
	if list, _ = db.Announcements(context.Background(), 1); !list[0].Unread {
		t.Fatal("新公告应当是未读")
	}
}
