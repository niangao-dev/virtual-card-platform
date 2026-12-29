package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math/big"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"virtual-card-platform/server/internal/issuer"
	"virtual-card-platform/server/internal/risk"
	"virtual-card-platform/server/internal/store"
	"virtual-card-platform/server/internal/worker"
)

var (
	amountPattern = regexp.MustCompile(`^\d{1,6}(\.\d{1,2})?$`)
	keyPattern    = regexp.MustCompile(`^[A-Za-z0-9-]{16,64}$`)
)

// productCache 避免每次打开页面都请求渠道。
type productCache struct {
	mu   sync.Mutex
	at   time.Time
	list []issuer.Product
}

func (a *api) products(ctx context.Context) ([]issuer.Product, error) {
	a.cache.mu.Lock()
	defer a.cache.mu.Unlock()
	if time.Since(a.cache.at) < time.Minute {
		return a.cache.list, nil
	}
	list, err := a.Issuer.Products(ctx)
	if err == nil {
		a.cache.list, a.cache.at = list, time.Now()
	}
	return list, err
}

func (a *api) withIssuer(next userHandler) userHandler {
	return func(w http.ResponseWriter, r *http.Request, u store.User) {
		if a.Issuer == nil {
			writeError(w, http.StatusServiceUnavailable, "channel_disabled", "开卡渠道还没有接通")
			return
		}
		next(w, r, u)
	}
}

func channelError(w http.ResponseWriter, r *http.Request, err error, message string) {
	slog.Error("渠道请求失败", "path", r.URL.Path, "error", err)
	writeError(w, http.StatusBadGateway, "channel_error", message)
}

func (a *api) listProducts(w http.ResponseWriter, r *http.Request, _ store.User) {
	list, err := a.products(r.Context())
	if err != nil {
		channelError(w, r, err, "暂时取不到卡产品，请稍后重试")
		return
	}
	type product struct {
		Code      string `json:"code"`
		BIN       string `json:"bin"`
		Network   string `json:"network"`
		Area      string `json:"area"`
		Remaining *int   `json:"remaining"` // null 表示由渠道实时校验
		Min       string `json:"min"`
	}
	out := []product{}
	for _, p := range list {
		v := product{Code: p.ProductCode, BIN: p.BIN, Network: p.Network, Area: p.IssuingArea, Min: p.MinInitial}
		if p.InventoryMode == "tracked" {
			v.Remaining = &p.Remaining
		}
		out = append(out, v)
	}
	writeJSON(w, http.StatusOK, map[string]any{"list": out, "fee": a.CardOpenFee})
}

func (a *api) createCards(w http.ResponseWriter, r *http.Request, u store.User) {
	var in struct {
		Key, Product, Amount, Note string
		Quantity                   int
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	if !keyPattern.MatchString(in.Key) || in.Quantity < 1 || in.Quantity > 20 || utf8.RuneCountInString(in.Note) > 100 {
		writeError(w, http.StatusBadRequest, "invalid_request", "开卡参数不正确")
		return
	}
	list, err := a.products(r.Context())
	if err != nil {
		channelError(w, r, err, "暂时取不到卡产品，请稍后重试")
		return
	}
	var p *issuer.Product
	for i := range list {
		if list[i].ProductCode == in.Product {
			p = &list[i]
		}
	}
	if p == nil {
		writeError(w, http.StatusBadRequest, "invalid_product", "这个卡产品已下架，请重新选择")
		return
	}
	amount, ok := new(big.Rat), amountPattern.MatchString(in.Amount)
	if ok {
		amount.SetString(in.Amount)
	}
	if low, valid := new(big.Rat).SetString(p.MinInitial); !ok || amount.Sign() <= 0 || (valid && amount.Cmp(low) < 0) {
		writeError(w, http.StatusBadRequest, "invalid_amount", "首充金额不能低于 "+p.MinInitial+" USDT")
		return
	}
	// 渠道账户的钱不够就不收单，免得用户的钱白白冻结
	fee, _ := new(big.Rat).SetString(a.CardOpenFee)
	need := new(big.Rat).Mul(new(big.Rat).Add(amount, fee), big.NewRat(int64(in.Quantity), 1))
	balance, err := a.Issuer.AvailableBalance(r.Context())
	if err != nil {
		channelError(w, r, err, "渠道暂时不可用，请稍后重试")
		return
	}
	if have, valid := new(big.Rat).SetString(balance); !valid || have.Cmp(need) < 0 {
		slog.Error("渠道账户余额不足，无法开卡", "balance", balance, "need", need.FloatString(2))
		writeError(w, http.StatusServiceUnavailable, "channel_funds", "暂时无法开卡，请稍后再试")
		return
	}
	body, err := json.Marshal(map[string]string{"product_code": p.ProductCode, "amount": amount.FloatString(2)})
	if err != nil {
		serverError(w, r, err)
		return
	}
	orders := make([]store.NewCardOrder, in.Quantity)
	for i := range orders {
		key := in.Key + "-" + strconv.Itoa(i+1)
		orders[i] = store.NewCardOrder{ClientKey: key, IdempotencyKey: "gr-" + strconv.FormatInt(u.ID, 10) + "-" + key,
			ProductCode: p.ProductCode, Network: p.Network, Amount: amount.FloatString(2), Fee: a.CardOpenFee, Note: in.Note, RequestBody: string(body)}
	}
	switch err := a.db.CreateCardOrders(r.Context(), u.ID, orders); {
	case errors.Is(err, store.ErrInsufficient):
		writeError(w, http.StatusPaymentRequired, "insufficient_balance", "余额不足，请先充值")
	case errors.Is(err, store.ErrRestricted):
		writeError(w, http.StatusForbidden, "restricted", "账户已被风控限制，不能开卡")
	case err != nil:
		serverError(w, r, err)
	default:
		writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true})
	}
}

func (a *api) listCards(w http.ResponseWriter, r *http.Request, u store.User) {
	cards, err := a.db.Cards(r.Context(), u.ID)
	if err != nil {
		serverError(w, r, err)
		return
	}
	orders, err := a.db.OpenOrders(r.Context(), u.ID)
	if err != nil {
		serverError(w, r, err)
		return
	}
	ops, err := a.db.CardOps(r.Context(), u.ID)
	if err != nil {
		serverError(w, r, err)
		return
	}
	fee, err := a.refundFeePercent(r.Context(), u.ID)
	respond(w, r, map[string]any{"cards": cards, "orders": orders, "ops": ops, "refundFeePercent": fee}, err)
}

// providerCard 确认卡属于当前用户。
func (a *api) providerCard(w http.ResponseWriter, r *http.Request, u store.User) (int64, bool) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	pid, err := a.db.ProviderCardID(r.Context(), u.ID, id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "卡片不存在")
		return 0, false
	}
	if err != nil {
		serverError(w, r, err)
		return 0, false
	}
	return pid, true
}

func (a *api) freezeCard(w http.ResponseWriter, r *http.Request, u store.User) {
	var in struct{ Frozen bool }
	if !readJSON(w, r, &in) {
		return
	}
	pid, ok := a.providerCard(w, r, u)
	if !ok {
		return
	}
	if !in.Frozen && u.Status != "active" {
		writeError(w, http.StatusForbidden, "restricted", "账户已被风控限制，不能解冻卡片")
		return
	}
	if err := a.Issuer.SetFrozen(r.Context(), pid, in.Frozen); err != nil {
		channelError(w, r, err, "操作结果待确认，请稍后刷新查看卡片状态")
		return
	}
	status := "active"
	if in.Frozen {
		status = "frozen"
	}
	if err := a.db.UpdateCard(r.Context(), pid, status, ""); err != nil {
		serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": status})
}

// revealCard 直接转交渠道返回的卡资料，不落库、不写日志。
func (a *api) revealCard(w http.ResponseWriter, r *http.Request, u store.User) {
	pid, ok := a.providerCard(w, r, u)
	if !ok {
		return
	}
	c, err := a.Issuer.CardDetail(r.Context(), pid, true)
	if err != nil || c.Number == "" {
		channelError(w, r, err, "暂时取不到卡资料，请稍后重试")
		return
	}
	slog.Info("查看卡资料", "user", u.ID, "provider_card", pid)
	address := ""
	if b := c.BillingAddress; b != nil {
		for _, v := range []string{b.LineOne, b.LineTwo, b.City, b.State, b.PostCode, b.Country} {
			if v != "" {
				address += ", " + v
			}
		}
		address = strings.TrimPrefix(address, ", ")
	}
	writeJSON(w, http.StatusOK, map[string]string{"number": c.Number, "cvv": c.CVV, "expire": c.Expire,
		"holder": strings.TrimSpace(c.FirstName + " " + c.LastName), "address": address})
}

func (a *api) transactions(w http.ResponseWriter, r *http.Request, u store.User) {
	p, err := a.db.Transactions(r.Context(), u.ID, r.URL.Query().Get("q"), page(r))
	respond(w, r, p, err)
}

func (a *api) ledger(w http.ResponseWriter, r *http.Request, u store.User) {
	p, err := a.db.Ledger(r.Context(), u.ID, page(r))
	respond(w, r, p, err)
}

func page(r *http.Request) int {
	n, _ := strconv.Atoi(r.URL.Query().Get("page"))
	return min(max(n, 1), 100000)
}

func (a *api) deposit(w http.ResponseWriter, r *http.Request, u store.User) {
	out := map[string]any{"enabled": false, "chains": a.Chains, "min": a.DepositMin, "feePercent": a.DepositFeePercent}
	if a.Wallet != nil && len(a.Chains) > 0 {
		addr, err := a.db.DepositAddress(r.Context(), u.ID, a.Wallet.Address)
		if err != nil {
			serverError(w, r, err)
			return
		}
		out["enabled"], out["address"] = true, addr
	}
	orders, err := a.db.ExactOrders(r.Context(), u.ID)
	if err != nil {
		serverError(w, r, err)
		return
	}
	out["exact"], out["orders"] = a.Exact, orders
	list, err := a.db.Deposits(r.Context(), u.ID)
	out["deposits"] = list
	respond(w, r, out, err)
}

func (a *api) createExactOrder(w http.ResponseWriter, r *http.Request, u store.User) {
	var in struct{ Chain, Amount string }
	if !readJSON(w, r, &in) {
		return
	}
	i := slices.IndexFunc(a.Exact, func(c worker.ExactChain) bool { return c.ID == in.Chain })
	if i < 0 {
		writeError(w, http.StatusBadRequest, "channel_disabled", "这条链还没有开放充值")
		return
	}
	amount, low := new(big.Rat), new(big.Rat)
	low.SetString(a.DepositMin)
	if !amountPattern.MatchString(in.Amount) {
		writeError(w, http.StatusBadRequest, "invalid_amount", "金额格式不正确，最多两位小数")
		return
	}
	if amount.SetString(in.Amount); amount.Cmp(low) < 0 {
		writeError(w, http.StatusBadRequest, "invalid_amount", "最低充值 "+a.DepositMin+" USDT")
		return
	}
	o, err := a.db.CreateExactOrder(r.Context(), u.ID, in.Chain, a.Exact[i].Address, in.Amount)
	switch {
	case errors.Is(err, store.ErrTooManyOrders):
		writeError(w, http.StatusConflict, "too_many_orders", "有 3 张订单还没付款，请先付款或等它们过期")
	case errors.Is(err, store.ErrNoAmountLeft):
		writeError(w, http.StatusConflict, "amount_busy", "这个金额暂时用满了，请换一个金额")
	default:
		respond(w, r, o, err)
	}
}

func (a *api) risk(w http.ResponseWriter, r *http.Request, u store.User) {
	s, err := a.db.RiskStats(r.Context(), u.ID)
	if err != nil {
		serverError(w, r, err)
		return
	}
	events, err := a.db.RiskEvents(r.Context(), u.ID)
	respond(w, r, map[string]any{"enforced": a.RiskEnforce, "minSamples": risk.MinSamples, "status": u.Status, "stats": s,
		"failureTiers": risk.Failure, "refundTiers": risk.Refund, "events": events}, err)
}

func (a *api) announcements(w http.ResponseWriter, r *http.Request, u store.User) {
	list, err := a.db.Announcements(r.Context(), u.ID)
	respond(w, r, list, err)
}

func (a *api) readAnnouncements(w http.ResponseWriter, r *http.Request, u store.User) {
	var in struct{ ID int64 }
	if !readJSON(w, r, &in) {
		return
	}
	respond(w, r, map[string]bool{"ok": true}, a.db.ReadAnnouncements(r.Context(), u.ID, in.ID))
}

func (a *api) me(w http.ResponseWriter, r *http.Request, u store.User) {
	available, err := a.db.Available(r.Context(), u.ID)
	respond(w, r, struct {
		store.User
		Available string `json:"available"`
	}{u, available}, err)
}

func respond(w http.ResponseWriter, r *http.Request, body any, err error) {
	if err != nil {
		serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, body)
}
