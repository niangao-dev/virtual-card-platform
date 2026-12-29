# 虚拟卡管理平台（脱敏展示版）

Go + PostgreSQL + Vue 3 的虚拟卡与资金账户平台。由开发中的项目整理而来，已去掉品牌、渠道信息和密钥，界面流程参考同类产品。

已完成：注册登录、钱包、USDT 充值、开卡、卡片充值 / 退款 / 冻结 / 销卡、交易记录、风控、公告。
未完成：提现、邀请返佣、开发者 API、找回密码、双重验证、登录限流、管理后台。

## 值得看的部分

| 问题 | 做法 | 代码 |
| --- | --- | --- |
| 渠道超时，不知道开卡成没成功 | 先冻结资金并登记订单，再请求渠道；结果不明时保持冻结，用同一个幂等键继续查，明确失败才退回 | `server/internal/store/cards.go`、`server/internal/worker/cards.go` |
| 同一张卡被同时操作 | 同一张卡同时只允许一个进行中的操作 | `server/internal/store/cardops.go` |
| 链上转账如何对应到订单 | 每个订单分配带尾数的精确金额，按金额自动入账，对不上的转人工认领 | `server/internal/store/exact.go`、`server/internal/worker/` |
| 金额精度 | 数据库用 `NUMERIC`，接口用字符串，不用浮点数 | `server/internal/store/schema/` |

## 结构

- `server/`：Go 后端，迁移在启动时按文件名顺序执行
- `web/`：Vue 3、TypeScript、Vite 前端
- `deploy/`：Nginx 配置
- `scripts/test.sh`：全部检查，GitHub Actions 也运行它

## 运行

```bash
cp .env.example .env      # 修改数据库密码
docker compose up -d --build
```

打开 http://127.0.0.1:18470/ 。不填发卡渠道密钥时，开卡功能关闭，其余页面可以正常查看。

检查：`scripts/test.sh`（只需要 Docker）

## 开发方式

日常用 Claude Code、Codex 和 Cursor 开发，给 AI 的项目约定写在 `CLAUDE.md`。每次改动后跑一遍自动测试。
