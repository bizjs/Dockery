# Changelog

本文件记录 Dockery 的所有重要变更。格式参考 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/),版本号遵循 [语义化版本](https://semver.org/lang/zh-CN/)。

## [0.13.0] - 2026-12-17

### 修复

- **registry**: backfill legacy artifact kinds on boot, skip non-image config fetches, and tighten Helm pull tags

### 新增

- **ui**: add artifact type filter to Catalog with URL state persistence
- **api**: support artifact kind group filtering in registry overview
- **ui**: display 4-group artifact icons, 7-kind detail badges, and full pull commands
- **api**: expose artifact metadata and env-driven registry host in registry APIs
- **api**: store artifact kind/type in repo_meta cache and skip accessory tags
- **api**: classify OCI manifest artifact kinds in registryfetch


## [0.12.0] - 2026-12-14

### 修复

- **api**: add per-IP rate limiting for auth endpoints and equalize disabled login timing
- **api**: revoke active browser sessions on password change and account disable
- **api**: enforce JSON-only body binding and same-origin CSRF checks
- **ci**: pass github.ref_name via env and validate release tag

### 文档

- add security audit report (2026-12-14)


## [0.11.3] - 2026-12-11

### 修复

- **ui**: filter BuildKit attestation unknown platforms from tag detail drawer
- **audit**: trust private proxy hops in Caddy to preserve real client IP

### 文档

- **blog**: update title and add architecture diagram to Dockery article
- **blog**: add WeChat article dockery-20261211 and cover image

### 新增

- **docs**: update architecture diagrams and add new HTML architecture documentation


## [0.11.2] - 2026-12-10

### 修复

- **ui**: remove duplicate button icon margins and stabilize settings/audit layout
- **ui**: prevent header subtitle layout shift on users page
- **ui**: prevent header subtitle layout shift and align tag bulk toolbar


## [0.11.1] - 2026-12-10

### 修复

- **ui**: redirect to login on mid-session 401 and preserve query string
- **ui**: restore shadcn cn utility and replace undefined theme tokens
- **registry**: populate tag detail digest and deduplicate shared-digest deletes
- **gc**: preserve untagged manifest revisions when pruning empty repos
- **registry**: cap upstream proxy and metadata response size at 16 MiB
- **data**: use single SQLite connection without shared cache
- **registry**: harden TagGuard path routing and digest verification


## [0.11.0] - 2026-12-03

### 修复

- **tests**: add verbose output to integration test command and update documentation
- update class names for consistent styling in various components
- update path resolution for alias in vite.config.ts

### 变更

- streamline service initialization and update route handlers for clarity
- remove legacy config reference handling and related services
- Refactor API service to use Echo framework
- **ui**: update components to use new radix-ui imports and improve structure
- update user management commands and documentation for emergency account recovery
- Refactor Dockery to replace nginx with Caddy as the reverse proxy
- update imports from 'react-router-dom' to 'react-router'
- Refactor user error handling in UsersViewModel to use localized error keys; update Catalog, Login, TagList, and TagTable components for improved i18n support; enhance audit service with new actions; ensure consistent error messaging across the application.
- remove unused dialog components and related hooks

### 文档

- update deployment guide to include Caddy trusted proxies configuration for client address logging

### 新增

- **auth**: enhance AuthService to include cleanup function for session management
- **config**: enhance configuration handling with reference resolution and body size limits
- enhance refresh handling in RepoMetaUsecase and update related tests for consistency
- update representative tag terminology to latestTag in English, Russian, and Chinese localization files
- update representative tag terminology and help text in English, Russian, and Chinese localization files
- add .env.example for environment variable configuration and update deployment documentation
- enhance configuration handling with DOCKERY_PUBLIC_URL and update deployment documentation
- add Russian language support with translations and update tests for language selection
- implement language selection feature with LanguageMenu component; update localization handling and tests
- enhance internationalization support by adding translation placeholders and updating locale files; improve user experience with consistent messaging in various components
- implement internationalization support across components and update translations
- add pnpm-workspace.yaml to Dockerfile and update package copy command
- add background styles and decoration to the login page
- implement internationalization support with language selection in user menu and login page
- add i18next and react-i18next for internationalization support


## [0.10.1] - 2026-12-02

### 新增

- add relative URLs configuration for blob uploads
- implement delete manifest functionality with immediate catalog refresh


## [0.10.0] - 2026-08-17

### 修复

- harden concurrency, injection, and request-racing issues

### 变更

- replace RegistryPolicyUsecase with RegistryPolicyBiz across the codebase

### 文档

- update docs
- clarify DOCKERY_IMAGE version tag format
- update dev setup to use make dev all-in-one stack
- **design**: drop deleted docker-compose.yaml references

### 新增

- update web
- allow set tag latest for overrides
- add dynamic tag overwrite protection settings and UI integration
- implement registry access control and tag guard policy
- add SystemSetting entity with CRUD operations


## [0.9.0] - 2026-06-08

### 修复

- **webhook**: decode body directly to handle distribution content-type

### 变更

- **catalog**: make PAGE_SIZE_OPTIONS single source of truth
- migrate viewmodel layer from local BaseViewModel to bizify

### 新增

- remove unused file
- **registry**: add server-side aggregated tag details endpoint


## [0.7.3] - 2026-04-25

### 修复

- **repo_meta**: use semver ordering in pickRepresentativeTag


## [0.7.2] - 2026-04-25

### 新增

- **catalog**: default sort to newest-first (updated desc)


## [0.7.1] - 2026-04-24

### 新增

- **gc**: resync repo_meta cache after garbage collection


## [0.7.0] - 2026-04-23

### 修复

- use biz-utils copyText for HTTP-localhost clipboard fallback

### 变更

- extract catalog fetch into registryfetch.Client


## [0.6.0] - 2026-04-23

### 变更

- extract registryfetch package, deduplicate registry HTTP logic
- **catalog**: replace client-side fan-out with server-side overview API

### 新增

- **catalog**: add repo_meta cache design and VM tests
- configurable reconciler interval and pkg→util scope rename
- **catalog**: add refresh button and debounce search input
- harden pull tracking, parallel child fetch, and shutdown
- add repo_meta catalog cache with webhooks and reconciler
- optimize UI


## [0.5.0] - 2026-04-23

### 修复

- OTEL_SDK_DISABLED not set

### 新增

- update UI


## [0.4.0] - 2026-04-22

### 文档

- add CHANGELOG.md and link it from both READMEs

### 新增

- **ci**: add git-cliff changelog automation on tag push
- unrestricted access when no repo patterns; enrich manifest sizes
## [0.2.0] - 2026-04-20


## [0.3.0] - 2026-04-21

### 新增
- 中英文 README 增加 `界面预览 / Screenshots` 区,包含 catalog、tag 列表、tag 详情、用户管理、维护 / GC、审计日志、登录共 7 张截图。

### 修复
- Tag 列表表头复选框与 body 水平 / 垂直未对齐:统一所有 `TableHead` 为 `px-4`,排序按钮改用 `-ml-3 h-8 px-3` 让文本与 body 对齐;body 复选框单元格补 `translate-y-[2px]`,与 shadcn `TableHead` 默认行为一致。

## [0.2.0] - 2026-04-20

### 新增
- **多架构 manifest list 支持**:tag 列表 Architecture 列在 multi-arch tag 上显示 `linux/amd64, linux/arm64`(3+ 平台折叠为 `首个 +N more`,hover 展开全部);tag 详情抽屉新增 Platforms 区,列出每个 platform 的 os/arch/variant、digest、size,并提供逐项 digest 复制。此前 multi-arch tag 在列表中会显示为 0 byte / 空 arch。
- **Tag 列表分页**:支持 25 / 50 / 100 / 200 行每页,首页 / 上一页 / 下一页 / 尾页控件;切换排序或 pageSize 时自动回到第 1 页。
- **批量删除 tag**:多选 checkbox,支持 Shift+Click 范围选择、"本页全选"、Clear;顺序删除并显示进度,失败的 tag 保留选中以便重试。
- **tag 名自然排序**:`v10` 现在排在 `v2` 之后(`localeCompare` 启用 `numeric: true`),替代原先的字典序。
- **生产部署说明**:中英文 README 增加 `docker run` / `docker compose` 示例,环境变量按 必须 / 常用 / 其他 三级分组,`/data` 存储章节强调 bind-mount。
- **推广博客** `docs/blogs/introducing-dockery.md`,及 V2EX 推广文案。
- **致谢区**(Acknowledgments):`distribution/distribution`(registry 协议实现)、`joxit/docker-registry-ui`(UX 参考)。

### 变更
- `README.md` 切换为中文主版本,英文版迁移到 `README_EN.md`。
- `docker-compose.ghcr.yml` 镜像名修正为 `ghcr.io/bizjs/dockery:latest`。
- 多架构 Docker 构建改用 `--platform=$BUILDPLATFORM` + `GOOS`/`GOARCH` 交叉编译,不再走 QEMU 模拟。
- Tag 列表 Created 列固定 24 小时制、宽度 200px。

## [0.1.0] - 2026-04-20

首个公开版本。单镜像 Docker Registry —— registry、API、Web UI 共住一个容器,同一个 nginx 端口对外。

### 新增
- **单容器部署**:nginx + supervisord 编排 `dockery-api`(:3001)、`distribution` v3.1.0(:5001)、nginx(:5000);三进程启停与健康就绪顺序由 supervisord 管。
- **Ed25519 JWT token 鉴权**:dockery-api 签,registry 通过 JWKS 验;docker CLI `WWW-Authenticate` → `/token`(Basic Auth)→ 短命 JWT → retry `/v2/`。token TTL / issuer 在 config.yaml 里可改。
- **账户与权限模型**:`users` + `repo_permissions` 存 SQLite,角色 `admin` / `write` / `view`,后两者支持 per-user glob 仓库模式;CLI 与 Web UI 共用同一套。
- **React 19 + Tailwind v4 Web UI**:登录、session cookie 鉴权、路由守卫、自助改密、仓库 catalog、tag 列表、tag 详情抽屉。
- **管理员页面**:用户管理(增删改、角色切换、启停、permission 授权抽屉)、审计日志(登录 / 令牌 / 管理操作,可按 actor / action / 时间过滤)、维护(触发 registry GC)。
- **空仓库自动清理**:删除最后一个 tag 后自动清理仓库目录。
- **一次性 CLI**(`dockery-api user list|create|grant|passwd|revoke|delete`):不启动 HTTP 服务也能管账号;拒绝删除或降级最后一个 admin。
- **多架构镜像发布**:`ghcr.io/bizjs/dockery`,`linux/amd64` + `linux/arm64`;`v*` tag 触发 GitHub Actions 构建 + SLSA 构建来源证明(build provenance attestations)。
- UI bundle 烤入 `APP_VERSION`,页脚显示版本号。

[Unreleased]: https://github.com/bizjs/Dockery/compare/v0.3.0...HEAD
[0.2.0]: https://github.com/bizjs/Dockery/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/bizjs/Dockery/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/bizjs/Dockery/releases/tag/v0.1.0
