// Package issuer 是发卡渠道开放 API V1 的客户端。
package issuer

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type Client struct {
	base        *url.URL
	key, secret string
	http        *http.Client
}

func New(baseURL, key, secret string) (*Client, error) {
	u, err := url.Parse(baseURL)
	if err != nil || u.Host == "" || strings.Trim(u.Path, "/") != "" {
		return nil, fmt.Errorf("Issuer 地址无效：%q", baseURL)
	}
	// 开卡接口最多等上游约 24 秒，超时要留足。
	return &Client{base: u, key: key, secret: secret, http: &http.Client{Timeout: 60 * time.Second}}, nil
}

// Error 是渠道明确返回的错误；网络错误和超时不是这个类型。
type Error struct {
	HTTP, Code                                 int
	Msg                                        string
	DeclineCode, DeclineReason, DeclineMessage string // 只有卡片操作会返回
}

func (e *Error) Error() string {
	return fmt.Sprintf("issuer http=%d code=%d: %s", e.HTTP, e.Code, e.Msg)
}

type Product struct {
	ProductCode   string `json:"product_code"`
	BIN           string `json:"bin"`
	Network       string `json:"network"`
	IssuingArea   string `json:"issuing_area"`
	Remaining     int    `json:"remaining_open_card_num"`
	InventoryMode string `json:"open_card_inventory_mode"`
	MinInitial    string `json:"min_initial_amount"`
}

type Card struct {
	CardID          int64  `json:"card_id"`
	BIN             string `json:"bin"`
	NumberMasked    string `json:"card_number_masked"`
	Status          string `json:"status"`
	AvailableAmount string `json:"available_amount"`
	MinRetained     string `json:"min_retained_balance"`
	FirstName       string `json:"first_name"`
	LastName        string `json:"last_name"`
	BillingAddress  *struct {
		LineOne  string `json:"address_line_one"`
		LineTwo  string `json:"address_line_two"`
		City     string `json:"city"`
		State    string `json:"state"`
		Country  string `json:"country"`
		PostCode string `json:"post_code"`
	} `json:"billing_address"`
	// 以下只在 reveal_sensitive=true 时返回，不落库、不写日志。
	Number string `json:"card_number"`
	CVV    string `json:"cvv"`
	Expire string `json:"expire"`
}

type Order struct {
	OrderNo           string `json:"order_no"`
	CardID            int64  `json:"card_id"`
	Status            string `json:"status"`
	RetryAfterSeconds int    `json:"retry_after_seconds"`
	DeclineMessage    string `json:"decline_message"`
}

// OpResult 合并了充值、退款和销卡的返回字段，各操作只用到其中一部分。
type OpResult struct {
	OrderNo           string `json:"order_no"`
	Status            string `json:"status"`
	FeeAmount         string `json:"fee_amount"`
	CreditAmount      string `json:"credit_amount"`   // 退款实际退回
	RefundedAmount    string `json:"refunded_amount"` // 销卡实际退回
	RetryAfterSeconds int    `json:"retry_after_seconds"`
	DeclineMessage    string `json:"decline_message"`
	State             *struct {
		Outcome          string `json:"outcome"`
		PollAfterSeconds int    `json:"poll_after_seconds"`
	} `json:"operation_state"`
}

var opPaths = map[string]string{"topup": "rechargeCard", "refund": "refundCard", "delete": "deleteCard"}

type Transaction struct {
	ID             int64  `json:"transaction_id"`
	CardID         int64  `json:"card_id"`
	Type           string `json:"type"`
	Status         string `json:"status"`
	AuthAmount     string `json:"auth_amount"`
	AuthCurrency   string `json:"auth_currency"`
	SettleAmount   string `json:"settle_amount"`
	SettleCurrency string `json:"settle_currency"`
	Merchant       string `json:"merchant_name"`
	AuthTime       string `json:"auth_time"`
	CreatedAt      string `json:"created_at"`
}

func (c *Client) AvailableBalance(ctx context.Context) (string, error) {
	var d struct {
		Available string `json:"available_balance"`
	}
	err := c.call(ctx, "getAccountBalance", []byte("{}"), "", &d)
	return d.Available, err
}

func (c *Client) Products(ctx context.Context) ([]Product, error) {
	var d struct{ List []Product }
	err := c.call(ctx, "getProductCode", []byte("{}"), "", &d)
	return d.List, err
}

// CreateCard 用保存下来的原始请求体发送，重试时 body 和 idemKey 都不能变。
func (c *Client) CreateCard(ctx context.Context, body []byte, idemKey string) (Order, error) {
	var o Order
	err := c.call(ctx, "createCard", body, idemKey, &o)
	return o, err
}

// CardOp 执行 topup、refund 或 delete，重试时 body 和 idemKey 都不能变。
func (c *Client) CardOp(ctx context.Context, kind string, body []byte, idemKey string) (OpResult, error) {
	var o OpResult
	path, ok := opPaths[kind]
	if !ok {
		return o, fmt.Errorf("不支持的卡片操作 %q", kind)
	}
	err := c.call(ctx, path, body, idemKey, &o)
	return o, err
}

func (c *Client) CardDetail(ctx context.Context, id int64, reveal bool) (Card, error) {
	var d Card
	err := c.callJSON(ctx, "cardDetail", map[string]any{"card_id": id, "reveal_sensitive": reveal}, "", &d)
	return d, err
}

func (c *Client) SetFrozen(ctx context.Context, id int64, frozen bool) error {
	status := "ACTIVE"
	if frozen {
		status = "CANCELLED"
	}
	return c.callJSON(ctx, "freezeCard", map[string]any{"card_id": id, "status": status}, rand.Text(), nil)
}

func (c *Client) Cards(ctx context.Context, page int) (list []Card, total int, err error) {
	var d struct {
		List  []Card
		Total int
	}
	err = c.callJSON(ctx, "getCardList", map[string]any{"page": page, "page_size": 100}, "", &d)
	return d.List, d.Total, err
}

func (c *Client) Transactions(ctx context.Context, since time.Time, page int) (list []Transaction, total int, err error) {
	var d struct {
		List  []Transaction
		Total int
	}
	err = c.callJSON(ctx, "cardTransaction", map[string]any{
		"page": page, "page_size": 100, "start_time": since.UTC().Format(time.RFC3339)}, "", &d)
	return d.List, d.Total, err
}

func (c *Client) callJSON(ctx context.Context, name string, in any, idemKey string, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	return c.call(ctx, name, body, idemKey, out)
}

func (c *Client) call(ctx context.Context, name string, body []byte, idemKey string, out any) error {
	path := "/api/open/v1/" + name
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base.Scheme+"://"+c.base.Host+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	ts, nonce := strconv.FormatInt(time.Now().Unix(), 10), rand.Text()
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", c.key)
	req.Header.Set("X-Timestamp", ts)
	req.Header.Set("X-Nonce", nonce)
	req.Header.Set("X-Signature", sign(c.secret, c.key, ts, nonce, strings.ToLower(c.base.Host), path, body, idemKey))
	switch name {
	case "rechargeCard", "refundCard", "deleteCard":
		// 请求渠道附带处理阶段和拒绝原因，才能分清“失败”和“还在核验”
		req.Header.Set("Accept", "application/json; issuer-card-state=1")
	}
	if idemKey != "" {
		req.Header.Set("Idempotency-Key", idemKey)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return err
	}
	var env struct {
		Code           *int
		Msg            string
		Data           json.RawMessage
		DeclineCode    string `json:"decline_code"`
		DeclineReason  string `json:"decline_reason"`
		DeclineMessage string `json:"decline_message"`
	}
	if err := json.Unmarshal(raw, &env); err != nil || env.Code == nil {
		// 不带正文：里面可能有卡资料
		return fmt.Errorf("issuer %s 返回了无法识别的内容，http=%d", name, res.StatusCode)
	}
	if res.StatusCode != http.StatusOK || *env.Code != 0 {
		return &Error{HTTP: res.StatusCode, Code: *env.Code, Msg: env.Msg,
			DeclineCode: env.DeclineCode, DeclineReason: env.DeclineReason, DeclineMessage: env.DeclineMessage}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(env.Data, out); err != nil {
		return fmt.Errorf("issuer %s 返回字段与文档不符", name)
	}
	return nil
}

func sign(secret, key, ts, nonce, host, path string, body []byte, idemKey string) string {
	sum := sha256.Sum256(body)
	canonical := strings.Join([]string{"ISSUERCARD-HMAC-SHA256-V1", key, ts, nonce, "POST", host, path, "",
		hex.EncodeToString(sum[:]), idemKey}, "\n")
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(canonical))
	return hex.EncodeToString(m.Sum(nil))
}
