package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math/big"
	"net/http"
	"strconv"

	"virtual-card-platform/server/internal/risk"
	"virtual-card-platform/server/internal/store"
)

// refundFeePercent 是退款率过高时的退款附加费，只在开启风控执行时收取。
func (a *api) refundFeePercent(ctx context.Context, userID int64) (int, error) {
	if !a.RiskEnforce {
		return 0, nil
	}
	s, err := a.db.RiskStats(ctx, userID)
	if err != nil || risk.Match(risk.Refund, s.Refunds, s.Settled) == nil {
		return 0, err
	}
	return risk.RefundFeePercent, nil
}

// createCardOp 受理卡片充值（topup）、退款（refund）和销卡（delete），结果由后台任务更新。
func (a *api) createCardOp(w http.ResponseWriter, r *http.Request, u store.User) {
	var in struct{ Key, Kind, Amount string }
	if !readJSON(w, r, &in) {
		return
	}
	if !keyPattern.MatchString(in.Key) || (in.Kind != "topup" && in.Kind != "refund" && in.Kind != "delete") {
		writeError(w, http.StatusBadRequest, "invalid_request", "操作参数不正确")
		return
	}
	// 网络中断后重试：已经受理过就直接返回，这时卡可能已经销了、余额也变了
	done, err := a.db.CardOpExists(r.Context(), u.ID, in.Key)
	if err != nil {
		serverError(w, r, err)
		return
	}
	if done {
		writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true})
		return
	}
	pid, ok := a.providerCard(w, r, u)
	if !ok {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	op := store.NewCardOp{CardID: id, Kind: in.Kind, Amount: "0", ClientKey: in.Key, IdempotencyKey: "gr-" + strconv.FormatInt(u.ID, 10) + "-op-" + in.Key}
	body := map[string]any{"card_id": pid}
	if in.Kind != "delete" {
		amount := new(big.Rat)
		if !amountPattern.MatchString(in.Amount) {
			writeError(w, http.StatusBadRequest, "invalid_amount", "金额格式不正确，最多两位小数")
			return
		}
		if amount.SetString(in.Amount); amount.Sign() <= 0 {
			writeError(w, http.StatusBadRequest, "invalid_amount", "金额必须大于 0")
			return
		}
		if !a.checkOpAmount(w, r, in.Kind, pid, amount) {
			return
		}
		op.Amount = amount.FloatString(2)
		body["amount"] = op.Amount
	}
	raw, err := json.Marshal(body)
	if err != nil {
		serverError(w, r, err)
		return
	}
	op.Body = string(raw)
	if in.Kind != "topup" {
		if op.FeePercent, err = a.refundFeePercent(r.Context(), u.ID); err != nil {
			serverError(w, r, err)
			return
		}
	}
	switch err := a.db.CreateCardOp(r.Context(), u.ID, op); {
	case errors.Is(err, store.ErrInsufficient):
		writeError(w, http.StatusPaymentRequired, "insufficient_balance", "余额不足，请先充值")
	case errors.Is(err, store.ErrRestricted):
		writeError(w, http.StatusForbidden, "restricted", "账户已被风控限制，不能充值卡片")
	case errors.Is(err, store.ErrCardBusy):
		writeError(w, http.StatusConflict, "card_busy", "这张卡还有操作在处理，请等它完成")
	case errors.Is(err, store.ErrCardFrozen):
		writeError(w, http.StatusConflict, "card_frozen", "卡片已冻结，请先解冻")
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "卡片不存在")
	case err != nil:
		serverError(w, r, err)
	default:
		writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true})
	}
}

// checkOpAmount 提前拦下肯定会失败的金额；渠道仍会做最终校验。
func (a *api) checkOpAmount(w http.ResponseWriter, r *http.Request, kind string, pid int64, amount *big.Rat) bool {
	if kind == "topup" {
		balance, err := a.Issuer.AvailableBalance(r.Context())
		if err != nil {
			channelError(w, r, err, "渠道暂时不可用，请稍后重试")
			return false
		}
		if have, valid := new(big.Rat).SetString(balance); !valid || have.Cmp(amount) < 0 {
			slog.Error("渠道账户余额不足，无法充值卡片", "balance", balance, "need", amount.FloatString(2))
			writeError(w, http.StatusServiceUnavailable, "channel_funds", "暂时无法充值卡片，请稍后再试")
			return false
		}
		return true
	}
	c, err := a.Issuer.CardDetail(r.Context(), pid, false)
	if err != nil {
		channelError(w, r, err, "渠道暂时不可用，请稍后重试")
		return false
	}
	max, valid := new(big.Rat).SetString(c.AvailableAmount)
	if !valid {
		return true
	}
	if keep, ok := new(big.Rat).SetString(c.MinRetained); ok {
		max.Sub(max, keep)
	}
	if amount.Cmp(max) > 0 {
		if max.Sign() < 0 {
			max.SetInt64(0)
		}
		message := "最多可退 " + max.FloatString(2) + " USDT"
		if c.MinRetained != "" {
			message += "，卡内至少要留 " + c.MinRetained
		}
		writeError(w, http.StatusBadRequest, "invalid_amount", message)
		return false
	}
	return true
}
