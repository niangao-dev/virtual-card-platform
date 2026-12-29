# CLAUDE.md

虚拟卡管理平台，前端 Vue 3 + TypeScript，后端 Go + PostgreSQL。结构和启动方法见 `README.md`。

## 约定

- 改完运行 `scripts/test.sh`，检查都在容器里跑。
- 界面流程参考同类产品，不使用其名称、图片和源码。
- 前端请求统一走 `web/src/api/client.ts`。接口路径以 `/api` 开头，错误格式为 `{"error":{"code","message"}}`。
- 已执行过的迁移文件不能再改，要新增文件。
- 金额用 `NUMERIC` 和字符串，不用浮点数。
- 完整卡号、CVV、密码和令牌不写日志；密钥只放 `.env`。
