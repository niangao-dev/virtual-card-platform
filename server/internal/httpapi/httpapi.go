// Package httpapi 负责路由、登录会话和响应格式。
package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"virtual-card-platform/server/internal/issuer"
	"virtual-card-platform/server/internal/store"
	"virtual-card-platform/server/internal/wallet"
	"virtual-card-platform/server/internal/worker"
)

// Options 里没有配置的渠道留空，对应功能会提示未开放。
type Options struct {
	Issuer                                     *issuer.Client
	CardOpenFee, DepositMin, DepositFeePercent string
	Wallet                                     *wallet.Deriver
	Chains                                     []worker.Chain
	RiskEnforce                                bool
	Exact                                      []worker.ExactChain
}

type api struct {
	Options
	db    *store.Store
	cache productCache
}

type userHandler = func(http.ResponseWriter, *http.Request, store.User)

func New(db *store.Store, o Options) http.Handler {
	if o.Chains == nil {
		o.Chains = []worker.Chain{}
	}
	if o.Exact == nil {
		o.Exact = []worker.ExactChain{}
	}
	a := &api{Options: o, db: db}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", a.health)
	mux.HandleFunc("POST /api/auth/register", a.register)
	mux.HandleFunc("POST /api/auth/login", a.login)
	mux.HandleFunc("POST /api/auth/logout", a.logout)
	for route, h := range map[string]userHandler{
		"GET /api/me":                  a.me,
		"GET /api/dashboard":           a.dashboard,
		"GET /api/ledger":              a.ledger,
		"GET /api/deposit":             a.deposit,
		"POST /api/deposit/orders":     a.createExactOrder,
		"GET /api/cards":               a.listCards,
		"POST /api/cards":              a.withIssuer(a.createCards),
		"POST /api/cards/{id}/freeze":  a.withIssuer(a.freezeCard),
		"POST /api/cards/{id}/reveal":  a.withIssuer(a.revealCard),
		"POST /api/cards/{id}/ops":     a.withIssuer(a.createCardOp),
		"GET /api/products":            a.withIssuer(a.listProducts),
		"GET /api/transactions":        a.transactions,
		"GET /api/risk":                a.risk,
		"GET /api/announcements":       a.announcements,
		"POST /api/announcements/read": a.readAnnouncements,
	} {
		mux.HandleFunc(route, a.withUser(h))
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "接口不存在")
	})
	// 拒绝浏览器发来的跨站写请求。
	return http.NewCrossOriginProtection().Handler(mux)
}

func (a *api) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := a.db.Ping(ctx); err != nil {
		writeError(w, http.StatusServiceUnavailable, "database_unavailable", "数据库不可用")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (a *api) dashboard(w http.ResponseWriter, r *http.Request, u store.User) {
	d, err := a.db.Dashboard(r.Context(), u.ID)
	if err != nil {
		serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}

func serverError(w http.ResponseWriter, r *http.Request, err error) {
	slog.Error("请求失败", "method", r.Method, "path", r.URL.Path, "error", err)
	writeError(w, http.StatusInternalServerError, "internal", "服务器出错，请稍后重试")
}
