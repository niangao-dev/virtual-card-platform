package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"virtual-card-platform/server/internal/store"
	"virtual-card-platform/server/internal/wallet"
	"virtual-card-platform/server/internal/worker"
)

func TestTronDeposits(t *testing.T) {
	const addr = "TKzxdSv2FZKQrEqkKVgp5DcwEXBEKMg2Ax"
	if !wallet.ValidTron(addr) || wallet.ValidTron(addr[:33]+"y") || wallet.ValidTron(wallet.TronUSDT) {
		t.Fatal("TRON 地址校验不对")
	}
	ctx := context.Background()
	pool, _ := setup(t)
	db := store.New(pool)
	var data []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": data, "meta": map[string]any{}})
	}))
	defer srv.Close()
	rule := store.DepositRule{FeePercent: "0.4", FixedFee: "2"}
	s := &worker.Tron{DB: db, API: srv.URL, Address: addr, Rule: rule}
	h := New(db, Options{Exact: []worker.ExactChain{worker.TronChain(addr, "2")}, DepositMin: "50", DepositFeePercent: "0.4"})
	a, b := &client{t: t, h: h}, &client{t: t, h: h}
	a.do("POST", "/api/auth/register", `{"email":"a@example.com","username":"a","password":"password1"}`, 201)
	b.do("POST", "/api/auth/register", `{"email":"b@example.com","username":"b","password":"password1"}`, 201)

	pay := func(hash, kind, contract, amount string) {
		v, _ := new(big.Rat).SetString(amount)
		data = append(data, map[string]any{"transaction_id": hash, "block_timestamp": time.Now().UnixMilli(), "from": "Tpayer", "to": addr, "type": kind,
			"value": new(big.Rat).Mul(v, big.NewRat(1000000, 1)).FloatString(0), "token_info": map[string]any{"address": contract, "decimals": 6}})
	}
	scan := func(c *client, want string) {
		t.Helper()
		if err := s.Scan(ctx); err != nil {
			t.Fatal(err)
		}
		if v := c.do("GET", "/api/me", "", 200)["available"]; v != want {
			t.Fatalf("余额 %v，期望 %s", v, want)
		}
	}

	a.do("POST", "/api/deposit/orders", `{"chain":"tron","amount":"49.99"}`, 400)
	a.do("POST", "/api/deposit/orders", `{"chain":"tron","amount":"100.001"}`, 400)
	first := a.do("POST", "/api/deposit/orders", `{"chain":"tron","amount":"100"}`, 200)["payAmount"].(string)
	// 尾数是随机的，固定成最小值，方便核对入账金额
	if _, err := pool.Exec(ctx, `UPDATE exact_orders SET pay_amount = 100.0001`); err != nil {
		t.Fatal(err)
	}
	first = "100.000100"
	second := b.do("POST", "/api/deposit/orders", `{"chain":"tron","amount":"100"}`, 200)["payAmount"].(string)
	if first == second || first == "100.000000" {
		t.Fatalf("金额不唯一：%s %s", first, second)
	}

	pay("t1", "Approval", wallet.TronUSDT, first) // 授权不是付款
	pay("t2", "Transfer", "TFakeToken", first)    // 假币
	pay("t3", "Transfer", wallet.TronUSDT, "100") // 没按精确金额付
	scan(a, "0.00")
	pay("t4", "Transfer", wallet.TronUSDT, first)
	scan(a, "97.60") // 扣 0.4% 和 2
	scan(a, "97.60")
	pay("t5", "Transfer", wallet.TronUSDT, first) // 同一订单付第二次，留给人工
	scan(a, "97.60")
	scan(b, "0.00")

	list, err := db.UnmatchedExact(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("待认领 %v %v，期望 2 笔", list, err)
	}
	if err := db.ClaimExact(ctx, "tron", "t3", "b@example.com", rule); err != nil {
		t.Fatal(err)
	}
	if err := db.ClaimExact(ctx, "tron", "t3", "b@example.com", rule); err == nil {
		t.Fatal("同一笔不能认领两次")
	}
	scan(b, "97.60")

	// 过期一小时内到的款照样入账
	if _, err := pool.Exec(ctx, `UPDATE exact_orders SET created_at = now() - interval '2 hours', expires_at = now() - interval '1 hour'`); err != nil {
		t.Fatal(err)
	}
	pay("t6", "Transfer", wallet.TronUSDT, second)
	if err := s.Scan(ctx); err != nil {
		t.Fatal(err)
	}
	if list, _ = db.UnmatchedExact(ctx); len(list) != 1 {
		t.Fatalf("过期后到账没有匹配：%v", list)
	}
	for range 3 {
		a.do("POST", "/api/deposit/orders", `{"chain":"tron","amount":"60"}`, 200)
	}
	a.do("POST", "/api/deposit/orders", `{"chain":"tron","amount":"60"}`, 409)
}

func TestSolanaDeposits(t *testing.T) {
	const addr = "5tzFkiKscXHK5ZXCGbXZxdw7gTjjD1mBwuoFbhUvuAi9"
	if !wallet.ValidSolana(addr) || wallet.ValidSolana(addr[:30]) || wallet.ValidSolana(wallet.SolanaUSDT) {
		t.Fatal("Solana 地址校验不对")
	}
	ctx := context.Background()
	pool, _ := setup(t)
	db := store.New(pool)
	now := time.Now().Unix()
	balance := func(mint, owner, amount string) any {
		return map[string]any{"mint": mint, "owner": owner, "uiTokenAmount": map[string]any{"amount": amount, "decimals": 6}}
	}
	type tx struct{ pre, post []any }
	txs := map[string]tx{
		"other": {nil, []any{balance(wallet.SolanaUSDT, "someone", "100000100")}},                                             // 转给别人
		"fake":  {nil, []any{balance("FakeMint", addr, "100000100")}},                                                         // 假币
		"out":   {[]any{balance(wallet.SolanaUSDT, addr, "200000100")}, []any{balance(wallet.SolanaUSDT, addr, "100000000")}}, // 转出
	}
	order := []string{"v1", "other", "fake", "out"} // v1 是节点不支持的交易版本，不能卡住后面的
	calls, limitAt := 0, -1
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Method string
			Params []any
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		reply := map[string]any{}
		switch in.Method {
		case "getTokenAccountsByOwner":
			reply["result"] = map[string]any{"value": []any{map[string]any{"pubkey": "ATA"}}}
		case "getSignaturesForAddress":
			list := []any{map[string]any{"signature": "failed", "blockTime": now, "err": map[string]any{"x": 1}}}
			for _, s := range order {
				list = append(list, map[string]any{"signature": s, "blockTime": now, "err": nil})
			}
			reply["result"] = append(list, map[string]any{"signature": "old", "blockTime": now - 86400, "err": nil})
		case "getTransaction":
			if calls == limitAt {
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			calls++
			v, ok := txs[in.Params[0].(string)]
			if !ok {
				reply["error"] = map[string]any{"code": -32015, "message": "unsupported version"}
				break
			}
			reply["result"] = map[string]any{"blockTime": now, "meta": map[string]any{"err": nil, "preTokenBalances": v.pre, "postTokenBalances": v.post},
				"transaction": map[string]any{"message": map[string]any{"accountKeys": []any{map[string]any{"pubkey": "payer"}}}}}
		}
		_ = json.NewEncoder(w).Encode(reply)
	}))
	defer srv.Close()
	rule := store.DepositRule{FeePercent: "0.4", FixedFee: "0"}
	s := &worker.Solana{DB: db, RPC: srv.URL, Address: addr, Rule: rule}
	a := &client{t: t, h: New(db, Options{Exact: []worker.ExactChain{worker.SolanaChain(addr, "0")}, DepositMin: "50", DepositFeePercent: "0.4"})}
	a.do("POST", "/api/auth/register", `{"email":"a@example.com","username":"a","password":"password1"}`, 201)
	a.do("POST", "/api/deposit/orders", `{"chain":"tron","amount":"100"}`, 400)
	a.do("POST", "/api/deposit/orders", `{"chain":"solana","amount":"100"}`, 200)
	if _, err := pool.Exec(ctx, `UPDATE exact_orders SET pay_amount = 100.0001`); err != nil {
		t.Fatal(err)
	}
	scan := func(want string, wantCalls int) {
		t.Helper()
		if err := s.Scan(ctx); err != nil {
			t.Fatal(err)
		}
		if v := a.do("GET", "/api/me", "", 200)["available"]; v != want || calls != wantCalls {
			t.Fatalf("余额 %v 查询 %d 次，期望 %s 和 %d 次", v, calls, want, wantCalls)
		}
	}
	scan("0.00", 4)
	txs["pay"] = tx{[]any{balance(wallet.SolanaUSDT, addr, "7000000")}, []any{balance(wallet.SolanaUSDT, addr, "107000100")}}
	order = append([]string{"pay"}, order...)
	scan("99.60", 5)
	s = &worker.Solana{DB: db, RPC: srv.URL, Address: addr, Rule: rule} // 重启后重扫不重复入账
	scan("99.60", 10)

	// 中途被限流：查到的先入账，下一轮只查剩下的
	a.do("POST", "/api/deposit/orders", `{"chain":"solana","amount":"200"}`, 200)
	if _, err := pool.Exec(ctx, `UPDATE exact_orders SET pay_amount = 200.0001 WHERE NOT paid`); err != nil {
		t.Fatal(err)
	}
	txs["pay2"] = tx{nil, []any{balance(wallet.SolanaUSDT, addr, "200000100")}}
	txs["late"] = tx{nil, []any{balance("FakeMint", addr, "1")}}
	order = append([]string{"pay2", "late"}, order...)
	limitAt = 11
	if err := s.Scan(ctx); err == nil {
		t.Fatal("被限流时应当报错")
	}
	if v := a.do("GET", "/api/me", "", 200)["available"]; v != "298.80" {
		t.Fatalf("被限流后余额 %v，期望 298.80", v)
	}
	limitAt = -1
	scan("298.80", 12)
}

func TestEVMExactDeposits(t *testing.T) {
	const addr = "0x70997970C51812dc3A010C7d01b50e0d17dc79C8"
	if !wallet.ValidEVM(addr) || wallet.ValidEVM(strings.ToLower(addr)) || wallet.ValidEVM(addr[:41]+"9") || wallet.ValidEVM(addr[2:]) {
		t.Fatal("EVM 地址校验不对")
	}
	ctx := context.Background()
	pool, _ := setup(t)
	db := store.New(pool)
	head, blockTime := int64(1000), time.Now().Unix()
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
			out = "0x38"
		case "eth_call":
			out = "0x12"
		case "eth_blockNumber":
			out = fmt.Sprintf("0x%x", head)
		case "eth_getBlockByNumber":
			out = map[string]any{"timestamp": fmt.Sprintf("0x%x", blockTime)}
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
	pay := func(block int64, contract, to, units string) {
		n, _ := new(big.Int).SetString(units, 10)
		pad := func(a string) string { return "0x" + strings.Repeat("0", 24) + strings.ToLower(a[2:]) }
		logs = append(logs, entry{block, map[string]any{"address": contract, "data": fmt.Sprintf("0x%064x", n), "logIndex": "0x1", "blockNumber": fmt.Sprintf("0x%x", block),
			"transactionHash": fmt.Sprintf("0x%064x", block),
			"topics":          []string{"0xddf252ad1be2c89b69c2b068fc378daa952ba7f163c4a11628f55a4df523b3ef", pad("0x" + strings.Repeat("a", 40)), pad(to)}}})
	}
	rule := store.DepositRule{FeePercent: "0.4", FixedFee: "0"}
	s := &worker.Deposits{DB: db, Chain: chain, Address: addr, Rule: rule}
	a := &client{t: t, h: New(db, Options{Exact: []worker.ExactChain{worker.EVMChain(chain, addr, "0")}, DepositMin: "50", DepositFeePercent: "0.4"})}
	a.do("POST", "/api/auth/register", `{"email":"a@example.com","username":"a","password":"password1"}`, 201)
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
	a.do("POST", "/api/deposit/orders", `{"chain":"bsc","amount":"100"}`, 200)
	if _, err := pool.Exec(ctx, `UPDATE exact_orders SET pay_amount = 100.0001`); err != nil {
		t.Fatal(err)
	}
	const exact = "100000100000000000000"                                // 100.0001，18 位小数
	pay(1001, "0x0000000000000000000000000000000000000bad", addr, exact) // 假币
	pay(1002, chain.Contract, "0x"+strings.Repeat("b", 40), exact)       // 转给别人
	pay(1003, chain.Contract, addr, "100000200000000000000")             // 金额差一点
	pay(1004, chain.Contract, addr, "1")                                 // 垃圾小额
	head = 1100
	scan("0.00")
	pay(1110, chain.Contract, addr, exact)
	head = 1120
	scan("0.00") // 确认数不够
	head = 1130
	scan("99.60")
	pay(1140, chain.Contract, addr, exact) // 同一订单付第二次，留给人工
	head = 1200
	scan("99.60")
	if _, err := pool.Exec(ctx, `UPDATE chain_cursors SET next_block = 1000`); err != nil {
		t.Fatal(err)
	}
	scan("99.60") // 重扫不重复入账

	list, err := db.UnmatchedExact(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("待认领 %+v %v，期望金额不对和重复付款两笔", list, err)
	}
	if err := db.ClaimExact(ctx, "bsc", fmt.Sprintf("0x%064x", 1003), "a@example.com", rule); err != nil {
		t.Fatal(err)
	}
	scan("199.20")

	// 下单之前就到的旧转账不能拿来抵新订单
	a.do("POST", "/api/deposit/orders", `{"chain":"bsc","amount":"200"}`, 200)
	if _, err := pool.Exec(ctx, `UPDATE exact_orders SET pay_amount = 200.0001 WHERE NOT paid`); err != nil {
		t.Fatal(err)
	}
	blockTime -= 3600
	pay(1210, chain.Contract, addr, "200000100000000000000")
	head = 1300
	scan("199.20")
}
