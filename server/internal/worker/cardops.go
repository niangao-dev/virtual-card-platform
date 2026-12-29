package worker

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"virtual-card-platform/server/internal/issuer"
	"virtual-card-platform/server/internal/store"
)

// Ops 处理到期的卡片充值、退款和销卡，重查时用同一个幂等键和请求体。
func (w *Cards) Ops(ctx context.Context) error {
	ops, err := w.DB.ClaimCardOps(ctx, 4)
	if err != nil {
		return err
	}
	var wg sync.WaitGroup
	for _, o := range ops {
		wg.Go(func() {
			if err := w.op(ctx, o); err != nil && ctx.Err() == nil {
				slog.Error("卡片操作还没有结果，稍后重查", "op", o.ID, "kind", o.Kind, "attempt", o.Attempts, "error", err)
			}
		})
	}
	wg.Wait()
	return nil
}

func (w *Cards) op(ctx context.Context, o store.DueCardOp) error {
	res, err := w.Issuer.CardOp(ctx, o.Kind, []byte(o.RequestBody), o.IdempotencyKey)
	if err != nil {
		var e *issuer.Error
		if errors.As(err, &e) && opRejected(o, e) {
			slog.Warn("渠道拒绝卡片操作", "op", o.ID, "kind", o.Kind, "error", err)
			return w.DB.FailCardOp(ctx, o.ID, "", opMessage(e.DeclineMessage, "渠道未受理，请核对金额和卡片状态"))
		}
		return err
	}
	status := strings.ToLower(res.Status)
	// 渠道说还在核验的，不管 status 写什么都接着等；充值成功后渠道内部补扣除外
	waiting := res.State != nil && res.State.Outcome == "pending"
	switch {
	case o.Kind == "topup" && status == "success":
		if strings.Trim(res.FeeAmount, "0.") != "" {
			slog.Warn("渠道收了充值手续费，用户没有承担", "op", o.ID, "fee", res.FeeAmount)
		}
		if err := w.DB.CompleteCardOp(ctx, o.ID, res.OrderNo, ""); err != nil {
			return err
		}
	case o.Kind == "refund" && status == "success" && res.CreditAmount != "" && !waiting:
		if err := w.DB.CompleteCardOp(ctx, o.ID, res.OrderNo, res.CreditAmount); err != nil {
			return err
		}
	case o.Kind == "delete" && status == "deleted" && res.RefundedAmount != "" && !waiting:
		return w.DB.CompleteCardOp(ctx, o.ID, res.OrderNo, res.RefundedAmount)
	case !waiting && (status == "failed" || (o.Kind == "topup" && status == "refunded")):
		return w.DB.FailCardOp(ctx, o.ID, res.OrderNo, opMessage(res.DeclineMessage, "渠道处理失败"))
	default:
		after := max(res.RetryAfterSeconds, min(60, 5<<min(o.Attempts-1, 4)))
		if res.State != nil {
			after = max(after, res.State.PollAfterSeconds)
		}
		return w.DB.DeferCardOp(ctx, o.ID, res.OrderNo, time.Duration(after)*time.Second)
	}
	// 马上更新卡余额；取不到也没关系，定时同步会补上
	if c, err := w.Issuer.CardDetail(ctx, o.ProviderCardID, false); err == nil {
		return w.DB.UpdateCard(ctx, o.ProviderCardID, cardStatus(c.Status), c.AvailableAmount)
	}
	return nil
}

// opRejected 判断渠道是否明确没有受理。拿不准的一律算没有结果，继续查。
func opRejected(o store.DueCardOp, e *issuer.Error) bool {
	if o.Kind == "delete" && (e.DeclineReason == "unsettled_transactions" || e.DeclineReason == "card_frozen") {
		return true
	}
	if e.DeclineReason == "closure_unconfirmed" || e.DeclineCode == "440002" {
		return false
	}
	return o.Attempts == 1 && (e.HTTP == 400 || e.HTTP == 403 || e.HTTP == 404)
}

func opMessage(fromChannel, fallback string) string {
	if fromChannel != "" {
		return fromChannel
	}
	return fallback
}
