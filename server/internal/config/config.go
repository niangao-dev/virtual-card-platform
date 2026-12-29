// Package config 从环境变量读取配置。
package config

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"

	"virtual-card-platform/server/internal/wallet"
)

type Config struct {
	ListenAddr, DatabaseURL string
	// Issuer 开卡渠道；密钥留空时开卡功能关闭。
	IssuerBaseURL, IssuerKey, IssuerSecret string
	// CardOpenFee 是向用户收取的单张开卡费（USDT）。
	CardOpenFee string
	// 专属地址充值，只用于没填固定地址的 BSC 和 Polygon；RPC 留空时不开放那条链。
	DepositXPub, BSCRPC, PolygonRPC string
	DepositMin, DepositFeePercent   string
	// 固定收款地址，靠唯一金额认人；地址或节点留空时不开放那条链。
	BSCAddress, BSCFixedFee, PolygonAddress, PolygonFixedFee string
	TronAddress, TronAPI, TronAPIKey, TronFixedFee           string
	SolanaAddress, SolanaRPC, SolanaFixedFee                 string
	// RiskEnforce 为 false 时只计算和展示风控，不自动处置。
	RiskEnforce bool
}

var amount = regexp.MustCompile(`^\d{1,6}(\.\d{1,2})?$`)

func Load() (Config, error) {
	c := Config{
		ListenAddr: env("LISTEN_ADDR", "127.0.0.1:8470"), DatabaseURL: os.Getenv("DATABASE_URL"),
		IssuerBaseURL: env("ISSUER_BASE_URL", "https://issuer.example.com"), IssuerKey: os.Getenv("ISSUER_API_KEY"), IssuerSecret: os.Getenv("ISSUER_API_SECRET"),
		CardOpenFee: env("CARD_OPEN_FEE", "0.30"),
		DepositXPub: os.Getenv("DEPOSIT_XPUB"), BSCRPC: os.Getenv("BSC_RPC_URL"), PolygonRPC: os.Getenv("POLYGON_RPC_URL"),
		DepositMin: env("DEPOSIT_MIN", "50"), DepositFeePercent: env("DEPOSIT_FEE_PERCENT", "0.4"),
		BSCAddress: os.Getenv("BSC_ADDRESS"), BSCFixedFee: env("BSC_FIXED_FEE", "0"), PolygonAddress: os.Getenv("POLYGON_ADDRESS"), PolygonFixedFee: env("POLYGON_FIXED_FEE", "0"),
		TronAddress: os.Getenv("TRON_ADDRESS"), TronAPI: env("TRON_API_URL", "https://api.trongrid.io"), TronAPIKey: os.Getenv("TRON_API_KEY"), TronFixedFee: env("TRON_FIXED_FEE", "2"),
		SolanaAddress: os.Getenv("SOLANA_ADDRESS"), SolanaRPC: os.Getenv("SOLANA_RPC_URL"), SolanaFixedFee: env("SOLANA_FIXED_FEE", "0"),
	}
	if c.DatabaseURL == "" {
		return c, errors.New("缺少环境变量 DATABASE_URL")
	}
	if (c.IssuerKey == "") != (c.IssuerSecret == "") {
		return c, errors.New("ISSUER_API_KEY 和 ISSUER_API_SECRET 必须同时填写")
	}
	for name, v := range map[string]string{"CARD_OPEN_FEE": c.CardOpenFee, "DEPOSIT_MIN": c.DepositMin, "DEPOSIT_FEE_PERCENT": c.DepositFeePercent, "BSC_FIXED_FEE": c.BSCFixedFee, "POLYGON_FIXED_FEE": c.PolygonFixedFee, "TRON_FIXED_FEE": c.TronFixedFee, "SOLANA_FIXED_FEE": c.SolanaFixedFee} {
		if !amount.MatchString(v) {
			return c, fmt.Errorf("%s 不是有效的数字：%q", name, v)
		}
	}
	if p, _ := strconv.ParseFloat(c.DepositFeePercent, 64); p >= 100 {
		return c, errors.New("DEPOSIT_FEE_PERCENT 必须小于 100")
	}
	for name, v := range map[string]string{"BSC_ADDRESS": c.BSCAddress, "POLYGON_ADDRESS": c.PolygonAddress} {
		if v != "" && !wallet.ValidEVM(v) {
			return c, fmt.Errorf("%s 不是有效的收款地址，请从钱包里原样复制", name)
		}
	}
	if c.TronAddress != "" && !wallet.ValidTron(c.TronAddress) {
		return c, errors.New("TRON_ADDRESS 不是有效的 TRON 收款地址")
	}
	if c.SolanaAddress != "" && !wallet.ValidSolana(c.SolanaAddress) {
		return c, errors.New("SOLANA_ADDRESS 不是有效的 Solana 钱包地址")
	}
	var err error
	if c.RiskEnforce, err = strconv.ParseBool(env("RISK_ENFORCE", "false")); err != nil {
		return c, errors.New("RISK_ENFORCE 只能是 true 或 false")
	}
	return c, nil
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
