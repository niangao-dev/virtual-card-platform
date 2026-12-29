package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"regexp"
	"strconv"
	"syscall"
	"time"

	"virtual-card-platform/server/internal/config"
	"virtual-card-platform/server/internal/httpapi"
	"virtual-card-platform/server/internal/issuer"
	"virtual-card-platform/server/internal/store"
	"virtual-card-platform/server/internal/wallet"
	"virtual-card-platform/server/internal/worker"
)

const usage = `用法：
  server                              启动服务
  server new-wallet                   生成收款钱包（请在自己的电脑上离线运行）
  server announce <标题> <正文>        发布公告
  server adjust <邮箱> <金额>          人工加减余额，如 100 或 -20.5
  server unban <邮箱>                  解除封禁或限制，退回没收的余额
  server card-ops                     列出超过 10 分钟没有结果的卡片充值、退款和销卡
  server card-op <编号> success [渠道实际退回金额] 或 failed   在 Issuer 后台核实后手动结束
  server unmatched                    列出没对上订单的转入
  server claim <链> <交易哈希> <邮箱>  把一笔没对上的转入记给用户`

func main() {
	if err := run(os.Args[1:]); err != nil {
		slog.Error("执行失败", "error", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if len(args) == 1 && args[0] == "new-wallet" {
		return newWallet()
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	pool, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	db := store.New(pool)

	switch {
	case len(args) == 0:
		return serve(ctx, cfg, db)
	case args[0] == "announce" && len(args) == 3:
		return db.Announce(ctx, args[1], args[2])
	case args[0] == "adjust" && len(args) == 3:
		if !regexp.MustCompile(`^-?\d{1,9}(\.\d{1,2})?$`).MatchString(args[2]) {
			return errors.New("金额格式不正确")
		}
		return db.Adjust(ctx, args[1], args[2], "ADJ-"+rand.Text())
	case args[0] == "unban" && len(args) == 2:
		return db.Unban(ctx, args[1])
	case args[0] == "card-ops" && len(args) == 1:
		list, err := db.StuckCardOps(ctx)
		for _, o := range list {
			fmt.Println(o.ID, o.CreatedAt.Format(time.DateTime), o.Email, o.Kind, o.Amount, "USDT，Issuer 卡", o.ProviderCardID, "订单", o.ProviderOrder, "已查", o.Attempts, "次")
		}
		return err
	case args[0] == "card-op" && (len(args) == 3 || len(args) == 4) && (args[2] == "success" || args[2] == "failed"):
		id, err := strconv.ParseInt(args[1], 10, 64)
		credit := ""
		if len(args) == 4 {
			credit = args[3]
		}
		if err != nil || (credit != "" && !regexp.MustCompile(`^\d{1,9}(\.\d{1,2})?$`).MatchString(credit)) {
			return errors.New("编号或金额格式不正确")
		}
		return db.ResolveCardOp(ctx, id, args[2] == "success", credit)
	case args[0] == "unmatched" && len(args) == 1:
		list, err := db.UnmatchedExact(ctx)
		for _, t := range list {
			fmt.Println(t.Chain, t.At.Format(time.DateTime), t.Amount, "USDT", t.TxHash, "来自", t.From)
		}
		return err
	case args[0] == "claim" && len(args) == 4:
		for _, c := range exactChains(cfg) {
			if c.ID == args[1] {
				return db.ClaimExact(ctx, c.ID, args[2], args[3], exactRule(cfg, c))
			}
		}
		return errors.New("这条链没有开放")
	}
	return errors.New(usage)
}

// exactChains 只列出地址和节点都填了的链，查不了账的链不能让客户付款。
func exactChains(cfg config.Config) (list []worker.ExactChain) {
	if cfg.BSCAddress != "" && cfg.BSCRPC != "" {
		list = append(list, worker.EVMChain(worker.BSC(cfg.BSCRPC), cfg.BSCAddress, cfg.BSCFixedFee))
	}
	if cfg.PolygonAddress != "" && cfg.PolygonRPC != "" {
		list = append(list, worker.EVMChain(worker.Polygon(cfg.PolygonRPC), cfg.PolygonAddress, cfg.PolygonFixedFee))
	}
	if cfg.TronAddress != "" {
		list = append(list, worker.TronChain(cfg.TronAddress, cfg.TronFixedFee))
	}
	if cfg.SolanaAddress != "" && cfg.SolanaRPC != "" {
		list = append(list, worker.SolanaChain(cfg.SolanaAddress, cfg.SolanaFixedFee))
	}
	return list
}

func exactRule(cfg config.Config, c worker.ExactChain) store.DepositRule {
	return store.DepositRule{FeePercent: cfg.DepositFeePercent, FixedFee: c.FixedFee}
}

func newWallet() error {
	mnemonic, xpub, err := wallet.Generate()
	if err != nil {
		return err
	}
	fmt.Printf("助记词（抄在纸上，谁拿到谁就能转走全部充值，不要发给任何人，也不要存到服务器）：\n\n%s\n\nDEPOSIT_XPUB（只能查账，填到服务器的 .env）：\n\n%s\n", mnemonic, xpub)
	return nil
}

func serve(ctx context.Context, cfg config.Config, db *store.Store) error {
	opt := httpapi.Options{CardOpenFee: cfg.CardOpenFee, DepositMin: cfg.DepositMin, DepositFeePercent: cfg.DepositFeePercent, RiskEnforce: cfg.RiskEnforce, Exact: exactChains(cfg)}
	if cfg.IssuerKey != "" {
		client, err := issuer.New(cfg.IssuerBaseURL, cfg.IssuerKey, cfg.IssuerSecret)
		if err != nil {
			return err
		}
		opt.Issuer = client
		cards := &worker.Cards{DB: db, Issuer: client}
		go worker.Loop(ctx, "开卡订单", 2*time.Second, cards.Orders)
		go worker.Loop(ctx, "卡片操作", 2*time.Second, cards.Ops)
		go worker.Loop(ctx, "卡片同步", 2*time.Minute, cards.Sync)
	}
	if cfg.DepositXPub != "" {
		d, err := wallet.New(cfg.DepositXPub)
		if err != nil {
			return err
		}
		opt.Wallet = d
		if cfg.BSCRPC != "" && cfg.BSCAddress == "" {
			opt.Chains = append(opt.Chains, worker.BSC(cfg.BSCRPC))
		}
		if cfg.PolygonRPC != "" && cfg.PolygonAddress == "" {
			opt.Chains = append(opt.Chains, worker.Polygon(cfg.PolygonRPC))
		}
		for _, c := range opt.Chains {
			s := &worker.Deposits{DB: db, Chain: c, Rule: store.DepositRule{Min: cfg.DepositMin, FeePercent: cfg.DepositFeePercent}}
			go worker.Loop(ctx, "充值扫描 "+c.ID, 15*time.Second, s.Scan)
		}
	}
	for _, c := range opt.Exact {
		var scan func(context.Context) error
		switch rule := exactRule(cfg, c); c.ID {
		case "bsc":
			scan = (&worker.Deposits{DB: db, Chain: worker.BSC(cfg.BSCRPC), Address: c.Address, Rule: rule}).Scan
		case "polygon":
			scan = (&worker.Deposits{DB: db, Chain: worker.Polygon(cfg.PolygonRPC), Address: c.Address, Rule: rule}).Scan
		case "solana":
			scan = (&worker.Solana{DB: db, RPC: cfg.SolanaRPC, Address: c.Address, Rule: rule}).Scan
		default:
			scan = (&worker.Tron{DB: db, API: cfg.TronAPI, APIKey: cfg.TronAPIKey, Address: c.Address, Rule: rule}).Scan
		}
		go worker.Loop(ctx, "充值扫描 "+c.ID, 15*time.Second, scan)
	}
	for name, off := range map[string]bool{"BSC": cfg.BSCAddress != "" && cfg.BSCRPC == "", "Polygon": cfg.PolygonAddress != "" && cfg.PolygonRPC == "", "Solana": cfg.SolanaAddress != "" && cfg.SolanaRPC == ""} {
		if off {
			slog.Warn("填了收款地址但没填节点，这条链暂不开放", "chain", name)
		}
	}
	if cfg.RiskEnforce {
		go worker.Loop(ctx, "风控", time.Minute, worker.Risk(db))
	}
	slog.Info("功能状态", "开卡", opt.Issuer != nil, "充值链", len(opt.Chains)+len(opt.Exact), "风控执行", cfg.RiskEnforce)

	srv := &http.Server{Addr: cfg.ListenAddr, Handler: httpapi.New(db, opt), ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	slog.Info("服务已启动", "addr", cfg.ListenAddr)

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
}
