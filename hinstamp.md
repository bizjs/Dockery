# Dockery 开发规则改进建议

本文汇总对现有 [AGENTS.md](AGENTS.md)、[架构设计](docs/dockery-design.md)、[CI 工作流](.github/workflows/ci.yml) 和 [回归测试指南](tests/README.md) 的调研结果。下列优先级表示建议的落地顺序。

## P0 · 对齐 CI 并保护权限和数据

### 按改动范围验证

| 改动范围 | 工作目录 | 验证步骤 |
| --- | --- | --- |
| 前端 | `apps/web-ui/` | 使用 `package.json` 固定的 pnpm 版本，依次运行 `pnpm install --frozen-lockfile`、`pnpm lint`、`pnpm test --run`、`pnpm build` |
| 后端 | `apps/api/` | 依次运行 `go build ./...`、`go vet ./...`、`make test` |
| API、集成测试或共享测试工具 | 仓库根目录 | 运行 `make test-integration` |
| 前后端应用、Docker 镜像、根 Makefile 或跨组件测试 | 仓库根目录 | 按[测试指南](tests/README.md)准备 Docker 和 Chromium，运行 `make test-e2e` |

- 涉及多个范围时合并执行相应检查。修改 `.github/workflows/ci.yml` 时覆盖全部检查。仅修改 Markdown 文档时检查链接、路径和命令即可。
- 现有后端指引只列出 `go test ./...`。CI 另有构建和静态检查，且 [API Makefile](apps/api/Makefile) 的 `make test` 会跳过 Ent 生成包并禁用测试结果缓存。修改 Ent Schema 时另行验证生成和迁移结果。
- 交付时说明哪些检查已通过、失败或跳过，并注明失败或跳过的原因。

### 仓库权限与代理路由

- 浏览器会话与 Docker Token 分开处理，共用仓库权限模型。管理员跳过模式匹配。其他角色未配置仓库模式时，其角色允许的操作适用于所有仓库。
- 修改授权逻辑时覆盖允许和拒绝两种结果。修改 Catalog 时，同时测试无限制用户的 SQL 查询和受限用户的模式过滤，核对筛选、排序、总数与分页。无权访问的仓库不得计入总数。
- 保留 [Caddy 路由顺序](docker/rootfs/etc/caddy/Caddyfile)。公共入口对 `/api/internal` 和子路径返回 404，匹配顺序优先于通用 API 和前端回退路由。
- 在 `/v2/*` 的 PUT 请求中，仅完成 Blob 上传的请求可直达 Distribution。其余 PUT 交给 API 处理，Manifest 写入必须经过 TagGuard。修改代理时通过公共端口验证这些行为。

### 数据与凭据

- 停止开发环境时优先运行 `make dev-down`。只有在用户明确授权清空数据后，才运行 `make dev-reset` 或删除持久化数据卷。
- 日志和测试失败输出应隐藏密码、Token、会话 Cookie 和签名私钥。根 [Makefile](Makefile) 的 `make dev` 启动提示只显示访问地址和用户名。

### 国际化

- 用户可见文案通过 i18next 管理。同步维护 [英文](apps/web-ui/src/locales/en.json)、[简体中文](apps/web-ui/src/locales/zh-CN.json)和[俄文](apps/web-ui/src/locales/ru.json)。
- 保持插值占位符和组件标签一致，按各语言的复数规则补齐变体。用 [i18n 测试](apps/web-ui/src/i18n.test.ts)验证，避免英文回退掩盖漏译。

## P1 · 保持升级兼容性并补充回归测试

### 后端与接口

- HTTP 处理、业务逻辑和持久化分别放在 `service`、`biz` 和 `data`。新增路由按权限放入既有的公开、会话或管理员分组。
- 修改 Ent Schema 后运行 `make ent`，修改依赖注入后运行 `make wire`。两者都变更时在 `apps/api/` 运行 `make api`，按顺序生成代码。不要直接编辑生成文件。
- SQLite 结构变更应使用旧版数据库验证升级、历史数据回填和再次启动，确认原有数据仍可读取。
- 修改 API 时同步检查 Go 响应、前端服务类型、契约测试和设计文档。保持已有客户端兼容，明确要求破坏性变更时记录迁移方式。
- 新增或调整环境变量时同步更新 [部署指南](docs/deployment.md)及适用的[配置示例](.env.example)。

### Registry 与前端

- Catalog 从 `repo_meta` 读取。修改缓存逻辑时检查 Webhook、定期对账和 GC 后重新同步。上游请求复用 `internal/util/registryfetch`。
- 处理仓库名、标签或 Manifest 时，覆盖多级仓库名、多架构镜像和非镜像 OCI 制品。可参考[仓库契约测试](tests/integration/registry_contracts_test.go)。
- 页面状态沿用 `bizify` ViewModel。复用 `services/api.ts`，浏览器的 Registry 请求统一由 `services/registry.service.ts` 访问 `/api/registry/*`。
- 保持下载的 shadcn 组件原样。业务包装放在 `src/components/ui/` 之外，共享样式兼容规则放在 `src/index.css`。复用现有主题变量。
- 保留已有的 URL 筛选、排序和分页状态。修改页面时按场景验证加载中、空数据、请求失败和权限不足的表现。

### 测试设计

- 修复缺陷时优先添加能复现问题的回归测试。纯业务逻辑用单元测试，HTTP 契约、持久化和权限用集成测试，浏览器操作、Docker CLI 和生产代理行为用 E2E 测试。
- 浏览器测试根据用户可见行为断言。异步操作等待明确条件，避免固定时长休眠。隔离测试数据和凭据，结束后清理本次创建的资源。

## P2 · 控制改动范围并分层维护规则

避免夹带无关重构、格式化或依赖升级。通用格式和类型检查交给 ESLint、TypeScript、Go 工具链及 CI。提交信息沿用 Conventional Commits，供发布工作流生成变更日志。

建议按下表逐步拆分规则。跨组件约束保留在根目录，子目录只记录本地差异。

| 建议文件 | 维护内容 |
| --- | --- |
| `AGENTS.md` | 全局架构、验证范围、代理边界、数据保护与提交规范 |
| `apps/api/AGENTS.md` | Go 分层、Ent、Wire、数据库迁移、权限与 Registry |
| `apps/web-ui/AGENTS.md` | React、bizify、组件、主题与国际化 |
| `tests/AGENTS.md` | 测试分层、隔离、Playwright 与 Docker 环境 |

## 外部参考

- [AGENTS.md 规范](https://agents.md/)介绍项目指令的内容与分层组织方式。
- [Playwright 最佳实践](https://playwright.dev/docs/best-practices)介绍测试隔离、用户可见行为和自动等待。
- [i18next 回退机制](https://www.i18next.com/principles/fallback)说明缺失翻译时如何选择其他语言的文案。
