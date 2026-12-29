// Package worker 是后台任务：开卡对账、卡片与交易同步、风控、链上充值扫描。
package worker

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"virtual-card-platform/server/internal/issuer"
	"virtual-card-platform/server/internal/risk"
	"virtual-card-platform/server/internal/store"
)

// Loop 每隔 every 运行一次 f，出错只记日志，直到 ctx 结束。
func Loop(ctx context.Context, name string, every time.Duration, f func(context.Context) error) {
	for {
		if err := f(ctx); err != nil && ctx.Err() == nil {
			slog.Error("后台任务失败", "task", name, "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
}

type Cards struct {
	DB     *store.Store
	Issuer *issuer.Client
}

// Orders 处理到期的开卡订单，新单和重查走同一条路：同一个幂等键、同一个请求体。
func (w *Cards) Orders(ctx context.Context) error {
	orders, err := w.DB.ClaimCardOrders(ctx, 4)
	if err != nil {
		return err
	}
	var wg sync.WaitGroup
	for _, o := range orders {
		wg.Go(func() {
			if err := w.order(ctx, o); err != nil && ctx.Err() == nil {
				slog.Error("开卡订单处理失败，稍后重查", "order", o.ID, "attempt", o.Attempts, "error", err)
			}
		})
	}
	wg.Wait()
	return nil
}

func (w *Cards) order(ctx context.Context, o store.DueOrder) error {
	res, err := w.Issuer.CreateCard(ctx, []byte(o.RequestBody), o.IdempotencyKey)
	if err != nil {
		// 只有第一次请求就被判定参数错误或无权限，才能确定渠道没有建单。
		// 其余错误（超时、5xx、限流、幂等冲突）都可能已经受理，保留冻结继续查。
		var apiErr *issuer.Error
		if errors.As(err, &apiErr) && o.Attempts == 1 && (apiErr.HTTP == 400 || apiErr.HTTP == 403) {
			slog.Warn("渠道拒绝开卡", "order", o.ID, "error", err)
			return w.DB.FailCardOrder(ctx, o.ID, "", "渠道未受理，资金已退回")
		}
		return err
	}
	switch {
	case res.OrderNo == "":
		return errors.New("渠道没有返回订单号")
	case res.Status == "success" && res.CardID > 0:
		card, err := w.Issuer.CardDetail(ctx, res.CardID, false)
		if err != nil {
			return err
		}
		if len(card.NumberMasked) < 10 {
			return errors.New("渠道返回的脱敏卡号不完整")
		}
		balance := card.AvailableAmount
		if balance == "" {
			balance = "0"
		}
		return w.DB.CompleteCardOrder(ctx, o.ID, store.IssuedCard{
			ProviderCardID: res.CardID, OrderNo: res.OrderNo, Balance: balance,
			BIN: card.NumberMasked[:6], Last4: card.NumberMasked[len(card.NumberMasked)-4:],
			Holder: strings.TrimSpace(card.FirstName + " " + card.LastName),
		})
	case res.Status == "failed" || res.Status == "refunded":
		msg := res.DeclineMessage
		if msg == "" {
			msg = "开卡失败"
		}
		return w.DB.FailCardOrder(ctx, o.ID, res.OrderNo, msg+"，资金已退回")
	default:
		// 5、10、20、40 秒，之后每分钟一次；不早于渠道建议的间隔
		after := time.Duration(max(res.RetryAfterSeconds, min(60, 5<<min(o.Attempts-1, 4)))) * time.Second
		return w.DB.DeferCardOrder(ctx, o.ID, res.OrderNo, res.Status, after)
	}
}

const maxPages = 100

// Sync 更新卡片余额、状态和近两周的交易。
func (w *Cards) Sync(ctx context.Context) error {
	for page := 1; page <= maxPages; page++ {
		list, total, err := w.Issuer.Cards(ctx, page)
		if err != nil {
			return err
		}
		for _, c := range list {
			if err := w.DB.UpdateCard(ctx, c.CardID, cardStatus(c.Status), c.AvailableAmount); err != nil {
				return err
			}
		}
		if len(list) == 0 || page*100 >= total {
			break
		}
	}
	since := time.Now().Add(-14 * 24 * time.Hour)
	for page := 1; page <= maxPages; page++ {
		list, total, err := w.Issuer.Transactions(ctx, since, page)
		if err != nil {
			return err
		}
		for _, t := range list {
			if err := w.DB.UpsertTransaction(ctx, transaction(t)); err != nil {
				return err
			}
		}
		if len(list) == 0 || page*100 >= total {
			break
		}
	}
	return nil
}

// cardStatus 对不认识的状态（如 sync_error）返回空，保留原状态。
func cardStatus(s string) string {
	switch strings.ToUpper(s) {
	case "ACTIVE":
		return "active"
	case "CANCELLED":
		return "frozen"
	}
	return ""
}

func transaction(t issuer.Transaction) store.ProviderTransaction {
	out := store.ProviderTransaction{ID: t.ID, CardID: t.CardID, Kind: strings.ToLower(t.Type), Status: txStatus(t.Status),
		Amount: t.AuthAmount, Currency: t.AuthCurrency, Merchant: t.Merchant}
	if out.Kind != "authorization" && t.SettleAmount != "" {
		out.Amount, out.Currency = t.SettleAmount, t.SettleCurrency
	}
	if out.Amount == "" {
		out.Amount = "0"
	}
	for _, v := range []string{t.AuthTime, t.CreatedAt} {
		if at, err := time.Parse(time.RFC3339, v); err == nil {
			out.At = at
			return out
		}
	}
	out.At = time.Now()
	return out
}

// txStatus：文档只给出 COMPLETE 一个例子，其余按常见写法归类，不认识的算处理中，不计入风控。
func txStatus(s string) string {
	switch strings.ToUpper(s) {
	case "COMPLETE", "COMPLETED", "SUCCESS", "SETTLED", "APPROVED":
		return "settled"
	case "FAILED", "FAIL", "DECLINED", "DECLINE", "REJECTED":
		return "declined"
	}
	return "pending"
}

// Risk 按档位处置账户，只在开启执行时运行。
func Risk(db *store.Store) func(context.Context) error {
	return func(ctx context.Context) error {
		all, err := db.AllRiskStats(ctx)
		if err != nil {
			return err
		}
		for _, s := range all {
			for _, r := range []struct {
				name  string
				match *risk.Tier
			}{
				{"消费失败率", risk.Match(risk.Failure, s.Declined, s.Settled+s.Declined)},
				{"退款率", risk.Match(risk.Refund, s.Refunds, s.Settled)},
			} {
				if r.match == nil || r.match.Action == "" {
					continue
				}
				if err := db.Punish(ctx, s.UserID, r.match.Action, r.name+"达到"+r.match.Name+"档"); err != nil {
					return err
				}
			}
		}
		return nil
	}
}
