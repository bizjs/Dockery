# Dockery 代码库安全审计报告

- **审计对象**：Dockery（Commit `6ebdb6c5682bb273bb2bb96d2fa5b0f1f8be88df`，`dev` 分支）
- **审计日期**：2026-12-14
- **审计方案**：离线完整单元审计（14 个审计单元 / 131 个源码文件，跳过 47 个生成文件；已执行单元审计、独立二次复核、跨单元不变量审查、历史安全修复审查与变体检索）
- **部署假设更新（维护者已确认）**：服务运行于**安全内网**，且**内部用户不会发起资源耗尽（DoS）类攻击**。
- **发现统计**：原始扫描共 **16 项**；按当前安全内网威胁模型重评并完成修复后：
  - **已修复（9 项）**：`F-17c1133574`（`7e771d9`）、`F-0df1d4c3c6` / `X-bb04810e6f`（`4f2c2cb`）、`F-5476fdf1d9` / `X-69edda7569`（`4321f8c`）、`F-bbe746f5ba` / `F-968c9de21f` / `X-914f747cd2` / `F-0a813f4d44`（`d8e43eb`）。
  - **风险接受 / 移出威胁模型（7 项）**：2 项 Action SHA 固定（`F-79b8a1abf6`、`X-10b7057c5c`，信任主流官方/社区 Action 与平台防御以控制维护成本）、3 项内部用户资源耗尽 DoS（`F-e9fb75a07f`、`F-65d884e300`、`F-95e10b9c2d`）、1 项公网明文端口暴露条件不成立（`F-73aa43c761`）、1 项内网 HTTP Cookie `Secure` 标志降级为建议项（`F-17ef978a33`）；原 `F-335407bc08` 已在二次复核中证伪。
- **全局不变量核查**：跨单元审查验证了全部 **9 项** 安全不变量（含 `/api/internal/*` 隔离、TagGuard 拦截、双认证体系隔离、管理员与仓库权限边界、前端 XSS 转义等），均未发现绕过缺陷。
- **独立复核与证伪**：单元初筛 13 项经独立二次复核确认 12 项、证伪 1 项；变体检索新增 4 项低危发现。

> [!NOTE]
> 本报告为静态源码自动化深度审计结果，不替代人工代码评审；在采取修复措施前请核对对应源码行。

---

## 审计缺口与范围说明

1. **未执行在线依赖漏洞扫描**：按本次离线审计方案，未运行 OSV 依赖漏洞查询（`scan-deps.cjs`）、依赖可达性分析及第三方依赖解析器源码拉取。
2. **4 项变体检索低危发现未做二次复核**：变体检索新增的 `X-10b7057c5c`、`X-bb04810e6f`、`X-914f747cd2`、`X-69edda7569` 均为 `low` 严重度且高置信度，未单独再派发二次复核。
3. **威胁模型假设**：本次审计基于“安全内网部署 + 内部用户不发起资源耗尽攻击 + 宿主机/容器运维人员受信任 + 排除纯上游组件缺陷”的前提进行风险定级。

---

## 中危发现（Medium）

### 1. 发布工作流中内联 `github.ref_name` 存在 GitHub Actions 脚本注入风险
- **编号**：`F-17c1133574` · **严重度**：Medium · **置信度**：High · **状态**：已修复（`7e771d9`）
- **位置**：`.github/workflows/build-and-push.yml:80`
- **攻击者**：拥有推送 `v*` Git Tag 权限的仓库协作者（即使受分支保护限制无法直接推送 `main`）。
- **触发路径**：推送 `v*` tag 触发工作流（第 22–24 行）→ `Resolve release tag` 步骤将 `${{ github.ref_name }}` 直接内联拼接到 bash `run` 脚本（第 80 行）→ 在具备 `contents:write`、`packages:write`、`id-token:write`、`attestations:write` 权限的 `build` job 中执行任意 shell 命令。
- **缺失控制**：与第 75 行通过环境变量传递 `inputs.tag` 不同，`github.ref_name` 直接内联插值，且写入 `$GITHUB_OUTPUT` 前未做严格的单行 SemVer 正则校验。
- **安全影响**：可在发布构建器中执行任意命令，导致未经授权发布带有效 provenance 签名的 GHCR 镜像、窃取 OIDC/发布凭据或篡改仓库内容。
- **修复建议**：通过 `env` 传入 `REF_NAME: ${{ github.ref_name }}`，并在写入 `$GITHUB_OUTPUT` 前用严格 SemVer 正则校验（拒绝换行符与 shell 元字符）。

### 2. 发布工作流未将第三方与构建 Actions 固定到不可变 Commit SHA
- **编号**：`F-79b8a1abf6` · **严重度**：Medium · **置信度**：High · **状态**：风险接受（信任主流官方/社区 Action 与平台防御）
- **位置**：`.github/workflows/build-and-push.yml:172`（及相关 `uses:` 行：`62, 84, 87, 95, 125, 139, 162, 172, 185, 194`）
- **攻击者**：上游 Action 维护者或攻陷上游 Action 仓库（如 `orhun/git-cliff-action`、`softprops/action-gh-release`）并篡改可变主版本标签（`@v3`/`@v4`/`@v6`/`@v7`）的攻击者。
- **缺失控制**：高权限发布工作流未将 Action 引用固定为 40 位 Commit SHA。
- **安全影响**：若上游标签被劫持，下次发布时将在具备写权限的 runner 中静默执行恶意代码，篡改 GitHub Release 或发布带合法签名的后门镜像。
- **修复建议**：将 `.github/workflows/build-and-push.yml` 中所有 Action（尤其是第三方 Action）固定为完整 40 位 Commit SHA，并在行尾注释版本号。

### 3. 刷新多架构 Manifest List 时存在无界 Goroutine 与 HTTP 请求扇出（DoS）
- **编号**：`F-e9fb75a07f` · **严重度**：Medium · **置信度**：High · **状态**：风险接受（安全内网假设下内部用户不发起 DoS）
- **位置**：`apps/api/internal/biz/repo_meta.go:391-405`
- **攻击者**：对任意仓库拥有 `push` 权限的已认证用户。
- **触发路径**：推送包含数千条目的 OCI Image Index / Manifest List（上限 16 MiB，`registryfetch.MaxResponseBytes`）→ webhook 或定时 reconciler 调用 `RepoMetaUsecase.RefreshOne`（第 326 行）→ `fetchRepoMeta`（第 373 行）→ 遍历 `manifest.Manifests` 为每个条目无限制启动一个 goroutine（第 391–405 行）→ 每个 goroutine 调用 `registry.ChildMeta` 签发 Ed25519 JWT 并发起最多 2 次本地 Registry HTTP 请求。
- **缺失控制**：`fetchRepoMeta` 缺少并发信号量（worker pool）与最大条目数上限。
- **安全影响**：低权限推送者可诱导 `dockery-api` 在每次推送及定时对账周期内产生数千并发 goroutine 与签名/HTTP 请求，耗尽 CPU、内存或文件描述符。
- **修复建议**：在 `fetchRepoMeta` 中使用固定大小信号量（如 4–8 并发）并限制单次处理的子 manifest 条目数上限。

### 4. `RegistryService.enrichManifestList` 存在无界 Goroutine 扇出（DoS）
- **编号**：`F-65d884e300` · **严重度**：Medium · **置信度**：High · **状态**：风险接受（安全内网假设下内部用户不发起 DoS）
- **位置**：`apps/api/internal/service/registry.go:783-786`
- **攻击者**：拥有某仓库 `push` 权限（或可拉取含超大 manifest list 仓库）的已认证用户。
- **触发路径**：请求 `GET /api/registry/<name>/manifests/<ref>` → `RegistryService.GetManifest`（第 721 行）→ `enrichManifestList`（第 750 行）→ 为 `manifest["manifests"]` 中每个条目无限制启动一个 goroutine 调用 `s.fetcher.ChildMeta`（第 783–786 行）。
- **缺失控制**：与同文件中的 `TagDetails`/`buildTagDetail`（已使用 12 槽信号量 `childSem`）不同，`enrichManifestList` 未限制并发数或条目上限。
- **安全影响**：单次 `GetManifest` 请求即可触发数千并发 goroutine 与上游 Distribution 请求，耗尽共享 CPU/内存与连接资源。
- **修复建议**：在 `enrichManifestList` 中复用 `tagDetailConcurrency` 信号量限制并发，并设置子条目富化数量上限。

### 5. 会话认证的 POST 接口缺少 CSRF 防护（且接受 Form 编码请求体）
- **编号**：`F-0df1d4c3c6` · **严重度**：Medium · **置信度**：High · **状态**：已修复（`4f2c2cb`）
- **位置**：`apps/api/internal/server/http.go:58`
- **攻击者**：控制与 Dockery 同站（same-site，例如同一主域名下的兄弟子域）页面的攻击者，诱骗已登录用户或管理员访问。
- **触发路径**：攻击页面提交 `Content-Type: application/x-www-form-urlencoded` 的 HTML 表单 POST 到 `POST /api/users`、`POST /api/users/:id/permissions`、`POST /api/admin/gc`、`POST /api/admin/rotate-signing-key` 或 `POST /api/auth/logout` → 由于 `dockery_session` 为 `SameSite=Lax`（`auth.go:242`），同站 POST 会携带 Cookie → `server/http.go:46-58` 未校验 CSRF Token 或 `Origin`/`Sec-Fetch-Site` → `httpapi.BindBody`（`bind.go:53-60`）解析表单体 → 以受害者身份执行特权操作。
- **缺失控制**：缺少 CSRF 中间件，且 `httpapi.BindBody` 接受浏览器简单请求允许的 `application/x-www-form-urlencoded`。
- **安全影响**：同站攻击者可借管理员会话创建管理员账号、授予仓库权限、轮换 JWT 签名密钥、触发 GC 或强制登出。
- **修复建议**：对会话认证的非安全方法（POST/PUT/PATCH/DELETE）增加 `Sec-Fetch-Site`/`Origin` 校验中间件（或 CSRF Token），并将 `httpapi.BindBody` 限制为仅接受 `application/json`。

### 6 & 7. 认证接口（`/api/auth/login` 与 `/token`）缺少速率限制（同根因合并）
- **编号**：`F-bbe746f5ba`、`F-968c9de21f` · **严重度**：Medium · **置信度**：High · **状态**：已修复（`d8e43eb`，跨单元已归为同一根因）
- **位置**：`apps/api/internal/server/routes.go:21`、`apps/api/internal/service/auth.go:58`、`apps/api/internal/service/token.go:70`
- **攻击者**：任意未认证的公网或局域网调用方。
- **触发路径**：高频向 `POST /api/auth/login` 或 `GET /token`（Basic Auth）发送凭据猜测 → Caddy、Echo 中间件及 Service 层均无限流 → 每次请求均执行 bcrypt 哈希校验并向 SQLite `audit_log` 表写入一条失败记录。
- **缺失控制**：缺少按 IP 与按用户名的速率限制、指数退避或尝试次数上限。
- **安全影响**：允许对任意账号（含管理员）进行无限制在线密码爆破，同时可通过高频 bcrypt 耗尽 CPU 并导致 SQLite 审计日志无限膨胀。
- **修复建议**：为 `POST /api/auth/login` 和携带认证信息的 `GET /token` 增加按 IP 与按用户名的速率限制/退避中间件。

### 8. 内存会话存储无容量上限，可导致内存耗尽 DoS
- **编号**：`F-95e10b9c2d` · **严重度**：Medium · **置信度**：High · **状态**：风险接受（安全内网假设下内部用户不发起 DoS）
- **位置**：`apps/api/internal/service/auth.go:209`
- **攻击者**：任意已认证用户（包括最低权限只读用户）。
- **触发路径**：不携带旧 `dockery_session` Cookie 重复调用 `POST /api/auth/login` → `AuthService.Login` → `s.sessions.start`（第 209 行）持续向 `webSessions.entries` 写入默认 TTL 为 7 天（第 164 行）的新会话条目。
- **缺失控制**：`webSessions.entries` 无全局或单用户最大会话数限制及淘汰策略，且登录接口无限流。
- **安全影响**：低权限用户可无限创建内存会话，耗尽服务器内存并导致 `dockery-api` 进程 OOM 崩溃。
- **修复建议**：为 `webSessions.entries` 增加单用户上限与全局上限（超限时淘汰最旧会话），并配合登录限流。

### 9. 修改密码后未使现有浏览器会话失效
- **编号**：`F-5476fdf1d9` · **严重度**：Medium · **置信度**：High · **状态**：已修复（`4321f8c`）
- **位置**：`apps/api/internal/service/user.go:255`
- **攻击者**：持有先前被盗 `dockery_session` Cookie 的攻击者。
- **触发路径**：用户本人或管理员通过 `PUT /api/users/:id/password` 修改密码 → `UserService.SetPassword` 更新密码哈希后未吊销 `webSessions` 中该用户的活跃会话 → `RequireSession`（`auth.go:91-110`）仅校验用户是否存在及是否禁用，旧 Cookie 继续有效。
- **缺失控制**：密码变更流程未调用会话吊销逻辑。
- **安全影响**：即使受害者或管理员通过改密应急处置，被盗会话 Cookie 仍可在最长 7 天（默认 TTL）内继续访问系统。
- **修复建议**：在 `webSessions`/`AuthService` 增加 `RevokeUser(userID int)` 方法，并在 `UserService.SetPassword` 成功后调用（自助改密时可选保留当前会话）。

### 10. 生产容器配置默认关闭会话 Cookie 的 `Secure` 标志
- **编号**：`F-17ef978a33` · **严重度**：Medium · **置信度**：High · **状态**：风险接受（安全内网；仓库文档 `docs/deployment.md:148,236-250` 已有记录）
- **位置**：`docker/rootfs/etc/dockery/config.yaml:29`
- **攻击者**：位于用户浏览器与 Dockery 部署之间的主动或被动网络攻击者。
- **触发路径**：容器内生产配置硬编码 `dockery.session.cookie_secure: false`，且无环境变量覆盖或基于 `DOCKERY_PUBLIC_URL` 的自动 HTTPS 检测 → `auth.go:240-243` 下发的 `dockery_session` Cookie 缺少 `Secure` 属性。
- **安全影响**：若用户访问了 HTTP 链接或未启用 HSTS 遭遇降级，浏览器将以明文发送 `dockery_session` Cookie，导致 Web UI 会话劫持。
- **修复建议**：当 `DOCKERY_PUBLIC_URL` 以 `https://` 开头时自动启用 `Secure` Cookie（或提供 `DOCKERY_COOKIE_SECURE` 环境变量覆盖）。

---

## 低危发现（Low）

### 11. CI 工作流未将第三方与 GitHub Actions 固定到 Commit SHA
- **编号**：`X-10b7057c5c` · **严重度**：Low · **置信度**：High · **状态**：风险接受（变体检索，信任主流官方/社区 Action）
- **位置**：`.github/workflows/ci.yml:110`（及相关 `uses:` 行：`41, 107, 110, 115, 139, 141, 182, 202, 203, 207, 211, 219`）
- **说明**：`ci.yml` 中 `pnpm/action-setup@v6` 等 Action 使用可变主版本标签。因该工作流权限收窄为 `contents:read`，影响低于 `F-79b8a1abf6`，但仍可能污染 CI 缓存或篡改测试结果。
- **修复建议**：将 `.github/workflows/ci.yml` 中所有 Action 固定为 40 位 Commit SHA。

### 12. `VerifyCredentials` 存在时间侧信道，可枚举被禁用账号
- **编号**：`F-0a813f4d44` · **严重度**：Low · **置信度**：High · **状态**：已修复（`d8e43eb`）
- **位置**：`apps/api/internal/biz/user.go:123-125`
- **说明**：用户不存在时代码会执行 `dummyHash` 的 bcrypt 比较以均衡耗时，但当 `user.Disabled == true` 时直接返回 `ErrInvalidCredentials` 而跳过了 bcrypt，导致未认证攻击者可通过响应耗时（<1ms vs bcrypt 耗时）区分被禁用账号与不存在/活跃账号。
- **修复建议**：在 `user.Disabled` 分支返回错误前同样执行一次 `bcrypt.CompareHashAndPassword`。

### 13. `POST /api/auth/login` 存在跨站登录 CSRF（Login CSRF）
- **编号**：`X-bb04810e6f` · **严重度**：Low · **置信度**：High · **状态**：已修复（`4f2c2cb`）
- **位置**：`apps/api/internal/service/auth.go:51`
- **说明**：由于 `POST /api/auth/login` 接受 `application/x-www-form-urlencoded` 且无 `Origin`/`Sec-Fetch-Site` 校验，任意跨站页面（不仅限于同站）均可强制受害者浏览器登录为攻击者控制的账号。
- **修复建议**：随 `F-0df1d4c3c6` 一并修复：限制 `BindBody` 仅接受 `application/json` 并校验 `Sec-Fetch-Site`/`Origin`。

### 14. 自助改密接口（`PUT /api/users/:id/password`）缺少速率限制
- **编号**：`X-914f747cd2` · **严重度**：Low · **置信度**：High · **状态**：已修复（`d8e43eb`）
- **位置**：`apps/api/internal/service/user.go:250`
- **说明**：`UserService.SetPassword` 调用 `VerifyCredentials` 验证 `old_password` 且无限流，窃取会话的攻击者可高速爆破旧密码，普通用户也可借此触发无界 bcrypt CPU 消耗。
- **修复建议**：为 `PUT /api/users/:id/password` 增加按账号与 IP 的速率限制，并记录失败审计日志。

### 15. 禁用账号时未吊销现有浏览器会话（重新启用后旧会话复活）
- **编号**：`X-69edda7569` · **严重度**：Low · **置信度**：High · **状态**：已修复（`4321f8c`）
- **位置**：`apps/api/internal/service/user.go:139`
- **说明**：管理员通过 `PATCH /api/users/:id` 禁用账号时未从 `webSessions` 清除该用户会话，`RequireSession` 拒绝禁用用户时也未删除该条目；一旦账号日后被重新启用，此前被盗的旧 Cookie 将在 7 天 TTL 内恢复有效。
- **修复建议**：禁用账号时调用 `RevokeUser(userID)`，并在 `RequireSession` 遇到禁用用户时主动删除该会话条目。

### 16. 生产 Compose 文件将 HTTP 端口 5001 绑定到全网卡（`0.0.0.0`）而非回环地址（条件性）
- **编号**：`F-73aa43c761` · **严重度**：Low（条件性） · **置信度**：High · **状态**：条件不成立（安全内网不暴露于不可信网络）
- **位置**：`docker-compose.ghcr.yml:11`
- **成立条件**：宿主机 TCP 5001 端口可从不可信网络直接访问（例如 Docker iptables 规则绕过 `ufw` 等主机防火墙）。
- **说明**：`docker-compose.ghcr.yml` 第 10 行注释假设同机反向代理终止 TLS，但第 11 行写为 `'5001:5000'`，默认暴露在 `0.0.0.0:5001`，可能允许攻击者绕过 TLS 反向代理直接明文访问 Caddy。
- **修复建议**：改为 `'127.0.0.1:5001:5000'`。

---

## 需维护者确认的环境事实

- **宿主机 5001 端口是否暴露于不可信网络**：决定条件性发现 `F-73aa43c761`（`docker-compose.ghcr.yml:11`）在具体部署环境中是否成立。

---

## 二次复核已证伪项

- **`F-335407bc08`（已证伪）**：*Caddy 默认将 `trusted_proxies` 设为 `private_ranges`，允许局域网客户端伪造 `X-Forwarded-For` 与审计 `client_ip`*。
  - **证伪理由**：将 `DOCKERY_TRUSTED_PROXIES` 默认设为 `private_ranges` 是为适配 Docker 网桥上的反向代理而明确设计的行为，且 `docs/deployment.md:232` 已清楚记录了该默认值及收窄方式（原发现误称其未文档化）。

---

## 处置结论总览（已修复 / 不修复）

| 编号 | 问题摘要 | 严重度 | 处置结论 | 说明 / Commit |
| :--- | :--- | :---: | :---: | :--- |
| `F-17c1133574` | 发布工作流内联 `github.ref_name` 脚本注入 | Medium | **已修复** | `7e771d9`（改走 `env` 并加 SemVer 校验） |
| `F-0df1d4c3c6` | 会话认证 POST 接口缺少 CSRF 防护 | Medium | **已修复** | `4f2c2cb`（`BindBody` 仅接受 JSON + `Sec-Fetch-Site`/`Origin` 校验） |
| `X-bb04810e6f` | `POST /api/auth/login` 跨站登录 CSRF | Low | **已修复** | `4f2c2cb`（同上） |
| `F-5476fdf1d9` | 修改密码后未使现有浏览器会话失效 | Medium | **已修复** | `4321f8c`（改密时吊销旧会话，自助改密保留当前会话） |
| `X-69edda7569` | 禁用账号时未吊销现有浏览器会话 | Low | **已修复** | `4321f8c`（禁用时吊销全部会话，中间件遇到禁用用户主动清除） |
| `F-bbe746f5ba` / `F-968c9de21f` | `/api/auth/login` 与 `/token` 缺少速率限制 | Medium | **已修复** | `d8e43eb`（增加有界按 IP 限流中间件） |
| `X-914f747cd2` | 自助改密接口缺少速率限制 | Low | **已修复** | `d8e43eb`（同上） |
| `F-0a813f4d44` | `VerifyCredentials` 禁用账号时间侧信道 | Low | **已修复** | `d8e43eb`（禁用分支补齐 `dummyHash` bcrypt 比较） |
| `F-79b8a1abf6` | 发布工作流 Actions 未固定 Commit SHA | Medium | **不修复** | 风险接受：信任主流官方/社区 Action 与 GitHub 平台防御 |
| `X-10b7057c5c` | CI 工作流 Actions 未固定 Commit SHA | Low | **不修复** | 风险接受：同上 |
| `F-e9fb75a07f` | `fetchRepoMeta` 多架构 Manifest List 无界 goroutine 扇出 | Medium | **不修复** | 风险接受：安全内网部署，内部用户不发起资源耗尽攻击 |
| `F-65d884e300` | `enrichManifestList` 无界 goroutine 扇出 | Medium | **不修复** | 风险接受：同上 |
| `F-95e10b9c2d` | `webSessions` 内存会话无容量上限 | Medium | **不修复** | 风险接受：同上 |
| `F-17ef978a33` | 生产容器配置默认关闭 Cookie `Secure` 标志 | Medium | **不修复** | 风险接受：安全内网部署（文档已说明 HTTPS 场景配置方式） |
| `F-73aa43c761` | `docker-compose.ghcr.yml` 绑定 `0.0.0.0:5001` | Low | **不修复** | 条件不成立：安全内网不暴露于不可信网络 |
| `F-335407bc08` | Caddy 默认 `trusted_proxies` 导致审计 IP 伪造 | Low | **不修复** | 二次复核已证伪：为适配 Docker 网桥反代的设计行为且已文档化 |
