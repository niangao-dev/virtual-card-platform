package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"virtual-card-platform/server/internal/store"
	"virtual-card-platform/server/internal/wallet"
)

// ExactChain 是固定地址收款、按唯一金额认人的链。
type ExactChain struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Contract string `json:"contract"`
	FixedFee string `json:"fixedFee"`
	// Confirmations 为 0 表示等链上最终确认。
	Confirmations int64  `json:"confirmations"`
	Address       string `json:"-"`
}

func TronChain(address, fixedFee string) ExactChain {
	return ExactChain{"tron", "TRON (TRC20)", wallet.TronUSDT, fixedFee, 0, address}
}

func SolanaChain(address, fixedFee string) ExactChain {
	return ExactChain{"solana", "Solana", wallet.SolanaUSDT, fixedFee, 0, address}
}

func EVMChain(c Chain, address, fixedFee string) ExactChain {
	return ExactChain{c.ID, c.Name, c.Contract, fixedFee, c.Confirmations, address}
}

type Tron struct {
	DB                   *store.Store
	API, APIKey, Address string
	Rule                 store.DepositRule
}

// Scan 读取收款地址已最终确认的 USDT 转入。每次多往前看一小时，避免漏掉晚确认的；重复的由数据库去重。
func (t *Tron) Scan(ctx context.Context) error {
	cursor, err := t.DB.ChainCursor(ctx, "tron", time.Now().UnixMilli())
	if err != nil {
		return err
	}
	since := cursor - time.Hour.Milliseconds()
	fingerprint := ""
	for range maxPages {
		q := url.Values{"only_confirmed": {"true"}, "only_to": {"true"}, "limit": {"200"}, "order_by": {"block_timestamp,asc"},
			"min_timestamp": {strconv.FormatInt(since, 10)}, "contract_address": {wallet.TronUSDT}}
		if fingerprint != "" {
			q.Set("fingerprint", fingerprint)
		}
		var page tronPage
		if err := t.get(ctx, "/v1/accounts/"+t.Address+"/transactions/trc20?"+q.Encode(), &page); err != nil {
			return err
		}
		var list []store.ExactTransfer
		for _, v := range page.Data {
			// 接口会混入 Approval（授权），那不是付款，只认 Transfer
			if v.Type != "Transfer" || v.To != t.Address || v.TokenInfo.Address != wallet.TronUSDT || v.TokenInfo.Decimals != 6 {
				continue
			}
			units, ok := new(big.Int).SetString(v.Value, 10)
			if !ok || v.TransactionID == "" || v.BlockTimestamp <= 0 {
				return errors.New("TRON 接口返回的转账记录格式不正确")
			}
			cursor = max(cursor, v.BlockTimestamp)
			if units.Sign() > 0 {
				list = append(list, store.ExactTransfer{Decimals: 6, TxHash: v.TransactionID, From: v.From, Units: v.Value, At: time.UnixMilli(v.BlockTimestamp)})
			}
		}
		if err := t.DB.SaveExactTransfers(ctx, "tron", t.Address, list, cursor, t.Rule); err != nil {
			return err
		}
		if fingerprint = page.Meta.Fingerprint; fingerprint == "" || len(page.Data) == 0 {
			return nil
		}
	}
	return nil
}

type tronPage struct {
	Success bool
	Data    []struct {
		TransactionID  string `json:"transaction_id"`
		BlockTimestamp int64  `json:"block_timestamp"`
		From, To       string
		Type, Value    string
		TokenInfo      struct {
			Address  string
			Decimals int
		} `json:"token_info"`
	}
	Meta struct{ Fingerprint string }
}

func (t *Tron) get(ctx context.Context, path string, out *tronPage) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, t.API+path, nil)
	if err != nil {
		return err
	}
	if t.APIKey != "" {
		req.Header.Set("TRON-PRO-API-KEY", t.APIKey)
	}
	res, err := rpcClient.Do(req)
	if err != nil {
		return fmt.Errorf("TRON 接口请求失败: %w", err)
	}
	defer res.Body.Close()
	if err := json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(out); err != nil || res.StatusCode != http.StatusOK || !out.Success {
		return fmt.Errorf("TRON 接口返回 http=%d", res.StatusCode)
	}
	return nil
}
