package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"time"

	"virtual-card-platform/server/internal/store"
)

type Chain struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Contract      string `json:"contract"`
	Confirmations int64  `json:"confirmations"`
	Decimals      int    `json:"-"`
	ChainID       int64  `json:"-"`
	RPC           string `json:"-"`
}

func BSC(rpc string) Chain {
	return Chain{"bsc", "BNB Smart Chain (BEP20)", "0x55d398326f99059fF775485246999027B3197955", 15, 18, 56, rpc}
}

func Polygon(rpc string) Chain {
	return Chain{"polygon", "Polygon", "0xc2132D05D31c914a87C6611C10748AEb04B58e8F", 128, 6, 137, rpc}
}

const (
	transferTopic = "0xddf252ad1be2c89b69c2b068fc378daa952ba7f163c4a11628f55a4df523b3ef"
	blockSpan     = 500
	addressBatch  = 200
)

type Deposits struct {
	DB    *store.Store
	Chain Chain
	// Address 是固定收款地址，按唯一金额认人；留空时用每个用户的专属地址。
	Address string
	Rule    store.DepositRule
	checked bool
}

var rpcClient = &http.Client{Timeout: 20 * time.Second}

// Scan 从上次的位置扫到最新的已确认区块。
func (d *Deposits) Scan(ctx context.Context) error {
	if !d.checked {
		if err := d.check(ctx); err != nil {
			return err
		}
		d.checked = true
	}
	head, err := d.number(ctx, "eth_blockNumber")
	if err != nil {
		return err
	}
	safe := head - d.Chain.Confirmations
	next, err := d.DB.ChainCursor(ctx, d.Chain.ID, safe)
	if err != nil {
		return err
	}
	// 必须在取得最新区块之后再读地址：扫过的区块不会回头再扫
	addrs := []string{d.Address}
	if d.Address == "" {
		if addrs, err = d.DB.DepositAddresses(ctx); err != nil {
			return err
		}
	}
	for next <= safe {
		to := min(next+blockSpan-1, safe)
		var found []store.Transfer
		for i := 0; i < len(addrs); i += addressBatch {
			list, err := d.logs(ctx, next, to, addrs[i:min(i+addressBatch, len(addrs))])
			if err != nil {
				return err
			}
			found = append(found, list...)
		}
		if err := d.save(ctx, found, to+1); err != nil {
			return err
		}
		next = to + 1
	}
	return nil
}

// check 确认节点和合约没有配错，防止把别的链或别的币当成 USDT 入账。
func (d *Deposits) save(ctx context.Context, found []store.Transfer, next int64) error {
	if d.Address == "" {
		return d.DB.SaveTransfers(ctx, d.Chain.ID, d.Chain.Decimals, found, next, d.Rule)
	}
	var list []store.ExactTransfer
	for _, t := range found {
		if !strings.EqualFold(t.To, d.Address) {
			continue
		}
		at, err := d.blockTime(ctx, t.Block)
		if err != nil {
			return err
		}
		list = append(list, store.ExactTransfer{TxHash: t.TxHash, From: t.From, Units: t.Units, Decimals: d.Chain.Decimals, At: at})
	}
	return d.DB.SaveExactTransfers(ctx, d.Chain.ID, d.Address, list, next, d.Rule)
}

func (d *Deposits) blockTime(ctx context.Context, block int64) (time.Time, error) {
	var b struct{ Timestamp string }
	if err := d.rpc(ctx, &b, "eth_getBlockByNumber", hex(block), false); err != nil {
		return time.Time{}, err
	}
	sec, err := parseHex(b.Timestamp)
	if err != nil || sec <= 0 {
		return time.Time{}, errors.New("节点返回的区块时间不正确")
	}
	return time.Unix(sec, 0), nil
}

func (d *Deposits) check(ctx context.Context) error {
	id, err := d.number(ctx, "eth_chainId")
	if err != nil {
		return err
	}
	if id != d.Chain.ChainID {
		return fmt.Errorf("%s 的 RPC 连到了链 %d", d.Chain.ID, id)
	}
	dec, err := d.number(ctx, "eth_call", map[string]string{"to": d.Chain.Contract, "data": "0x313ce567"}, "latest")
	if err != nil {
		return err
	}
	if dec != int64(d.Chain.Decimals) {
		return fmt.Errorf("%s 的 USDT 精度是 %d，与预期不符", d.Chain.ID, dec)
	}
	return nil
}

func (d *Deposits) logs(ctx context.Context, from, to int64, addrs []string) ([]store.Transfer, error) {
	topics := make([]string, len(addrs))
	for i, a := range addrs {
		topics[i] = "0x" + strings.Repeat("0", 24) + strings.ToLower(strings.TrimPrefix(a, "0x"))
	}
	var raw []struct {
		Address         string
		Topics          []string
		Data            string
		TransactionHash string
		LogIndex        string
		BlockNumber     string
		Removed         bool
	}
	if err := d.rpc(ctx, &raw, "eth_getLogs", map[string]any{
		"address": d.Chain.Contract, "fromBlock": hex(from), "toBlock": hex(to), "topics": []any{transferTopic, nil, topics}}); err != nil {
		return nil, err
	}
	var out []store.Transfer
	for _, l := range raw {
		if l.Removed || !strings.EqualFold(l.Address, d.Chain.Contract) || len(l.Topics) != 3 || l.Topics[0] != transferTopic || len(l.Topics[1]) != 66 || len(l.Topics[2]) != 66 {
			continue
		}
		units, ok := new(big.Int).SetString(strings.TrimPrefix(l.Data, "0x"), 16)
		index, err := parseHex(l.LogIndex)
		block, blockErr := parseHex(l.BlockNumber)
		if !ok || err != nil || blockErr != nil || l.TransactionHash == "" {
			return nil, errors.New("节点返回的转账记录格式不正确")
		}
		if units.Sign() > 0 {
			out = append(out, store.Transfer{TxHash: strings.ToLower(l.TransactionHash), LogIndex: index, Block: block, From: "0x" + l.Topics[1][26:], To: "0x" + l.Topics[2][26:], Units: units.String()})
		}
	}
	return out, nil
}

func (d *Deposits) number(ctx context.Context, method string, params ...any) (int64, error) {
	var s string
	if err := d.rpc(ctx, &s, method, params...); err != nil {
		return 0, err
	}
	return parseHex(s)
}

func (d *Deposits) rpc(ctx context.Context, out any, method string, params ...any) error {
	return jsonRPC(ctx, d.Chain.ID, d.Chain.RPC, out, method, params...)
}

// rpcError 是节点明确返回的错误。
type rpcError struct {
	Code    int
	Message string
}

func (e *rpcError) Error() string { return fmt.Sprintf("节点返回 %d %s", e.Code, e.Message) }

func jsonRPC(ctx context.Context, chain, endpoint string, out any, method string, params ...any) error {
	if params == nil {
		params = []any{}
	}
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return errors.New("RPC 地址无效")
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := rpcClient.Do(req)
	if err != nil {
		// 原始错误带完整网址，里面可能有节点密钥
		return fmt.Errorf("%s 节点请求失败: %s", chain, method)
	}
	defer res.Body.Close()
	var env struct {
		Result json.RawMessage
		Error  *rpcError
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 32<<20)).Decode(&env); err != nil {
		return fmt.Errorf("%s 节点返回 http=%d，无法解析", chain, res.StatusCode)
	}
	if env.Error != nil {
		return fmt.Errorf("%s %s: %w", chain, method, env.Error)
	}
	if len(env.Result) == 0 || string(env.Result) == "null" {
		return fmt.Errorf("%s 节点 %s 没有返回结果", chain, method)
	}
	return json.Unmarshal(env.Result, out)
}

func hex(n int64) string { return "0x" + strconv.FormatInt(n, 16) }

func parseHex(s string) (int64, error) {
	return strconv.ParseInt(strings.TrimPrefix(s, "0x"), 16, 64)
}
