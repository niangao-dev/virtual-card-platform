package worker

import (
	"context"
	"errors"
	"log/slog"
	"math/big"
	"time"

	"virtual-card-platform/server/internal/store"
	"virtual-card-platform/server/internal/wallet"
)

const solanaPace = 150 * time.Millisecond

type Solana struct {
	DB           *store.Store
	RPC, Address string
	Rule         store.DepositRule
	seen         map[string]bool // 已处理的签名，省去重复查询；去重仍以数据库为准
}

type solanaBalance struct {
	Mint, Owner   string
	UITokenAmount struct {
		Amount   string
		Decimals int
	} `json:"uiTokenAmount"`
}

// Scan 找出收款钱包已最终确认的 USDT 转入。金额取交易前后的余额差，不解析转账指令。
func (s *Solana) Scan(ctx context.Context) error {
	cursor, err := s.DB.ChainCursor(ctx, "solana", time.Now().UnixMilli())
	if err != nil {
		return err
	}
	since := (cursor - time.Hour.Milliseconds()) / 1000
	if s.seen == nil || len(s.seen) > 20000 {
		s.seen = map[string]bool{}
	}
	// 钱包第一次收到 USDT 之前，代币账户还不存在，这里会是空的
	var accounts struct{ Value []struct{ Pubkey string } }
	if err := s.call(ctx, &accounts, "getTokenAccountsByOwner", s.Address, map[string]string{"mint": wallet.SolanaUSDT},
		map[string]string{"encoding": "jsonParsed", "commitment": "finalized"}); err != nil {
		return err
	}
	var list []store.ExactTransfer
	var done []string
	var scanErr error
	next := cursor
scan:
	for _, acc := range accounts.Value {
		sigs, err := s.signatures(ctx, acc.Pubkey, since)
		if err != nil {
			scanErr = err
			break
		}
		for _, sig := range sigs {
			// 免费节点每秒只允许约 10 次请求
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(solanaPace):
			}
			t, at, err := s.transfer(ctx, sig)
			if err != nil {
				scanErr = err
				break scan
			}
			if t != nil {
				list = append(list, *t)
			}
			next = max(next, at)
			done = append(done, sig)
		}
	}
	if scanErr != nil {
		next = cursor // 没查完：先保存查到的，游标不动，下一轮接着查剩下的
	}
	if err := s.DB.SaveExactTransfers(ctx, "solana", s.Address, list, next, s.Rule); err != nil {
		return err
	}
	for _, sig := range done {
		s.seen[sig] = true
	}
	return scanErr
}

// signatures 从新到旧翻页，直到 since（秒）为止，跳过失败的和处理过的。
func (s *Solana) signatures(ctx context.Context, account string, since int64) ([]string, error) {
	var out []string
	before := ""
	for range maxPages {
		opt := map[string]any{"limit": 1000, "commitment": "finalized"}
		if before != "" {
			opt["before"] = before
		}
		var page []struct {
			Signature string
			BlockTime int64
			Err       any
		}
		if err := s.call(ctx, &page, "getSignaturesForAddress", account, opt); err != nil {
			return nil, err
		}
		for _, v := range page {
			if v.BlockTime != 0 && v.BlockTime < since {
				return out, nil
			}
			if v.Err == nil && !s.seen[v.Signature] {
				out = append(out, v.Signature)
			}
			before = v.Signature
		}
		if len(page) < 1000 {
			return out, nil
		}
	}
	return nil, errors.New("Solana 待处理的交易过多")
}

func (s *Solana) transfer(ctx context.Context, sig string) (*store.ExactTransfer, int64, error) {
	var tx struct {
		BlockTime int64
		Meta      struct {
			Err               any
			PreTokenBalances  []solanaBalance
			PostTokenBalances []solanaBalance
		}
		Transaction struct {
			Message struct{ AccountKeys []struct{ Pubkey string } }
		}
	}
	err := s.call(ctx, &tx, "getTransaction", sig, map[string]any{"encoding": "jsonParsed", "commitment": "finalized", "maxSupportedTransactionVersion": 0})
	var e *rpcError
	if errors.As(err, &e) && e.Code == -32015 {
		// 不支持的交易版本：跳过，否则后面的充值都会被它卡住
		slog.Error("Solana 交易版本不支持，请人工核对这笔转入", "signature", sig)
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	if tx.Meta.Err != nil {
		return nil, 0, nil
	}
	if tx.BlockTime <= 0 || len(tx.Transaction.Message.AccountKeys) == 0 {
		return nil, 0, errors.New("Solana 节点返回的交易格式不正确")
	}
	delta, err := s.sum(tx.Meta.PostTokenBalances)
	if err != nil {
		return nil, 0, err
	}
	pre, err := s.sum(tx.Meta.PreTokenBalances)
	if err != nil {
		return nil, 0, err
	}
	at := tx.BlockTime * 1000
	if delta.Sub(delta, pre).Sign() <= 0 {
		return nil, at, nil // 转出或无变化
	}
	return &store.ExactTransfer{Decimals: 6, TxHash: sig, From: tx.Transaction.Message.AccountKeys[0].Pubkey, Units: delta.String(), At: time.Unix(tx.BlockTime, 0)}, at, nil
}

// sum 只计收款钱包名下的 USDT，别的代币和别人的账户都不算。
func (s *Solana) sum(list []solanaBalance) (*big.Int, error) {
	total := new(big.Int)
	for _, b := range list {
		if b.Mint != wallet.SolanaUSDT || b.Owner != s.Address {
			continue
		}
		v, ok := new(big.Int).SetString(b.UITokenAmount.Amount, 10)
		if !ok || b.UITokenAmount.Decimals != 6 {
			return nil, errors.New("Solana 节点返回的余额格式不正确")
		}
		total.Add(total, v)
	}
	return total, nil
}

func (s *Solana) call(ctx context.Context, out any, method string, params ...any) error {
	return jsonRPC(ctx, "solana", s.RPC, out, method, params...)
}
