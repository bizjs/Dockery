# Dockery 部署指南

面向自托管运维者的实战手册。覆盖从 0 到 1 的拉起、配置参考、生产加固、常见运维动作。

> 设计原理与架构细节见 [`dockery-design.md`](./dockery-design.md)。本文只讲**怎么部署和配置**。

## 目录

- [1. 前置准备](#1-前置准备)
- [2. 快速部署](#2-快速部署)
- [3. 首次启动:会发生什么](#3-首次启动会发生什么)
- [4. 配置参数总表](#4-配置参数总表)
  - [4.1 容器环境变量](#41-容器环境变量)
  - [4.2 dockery-api YAML 配置](#42-dockery-api-yaml-配置)
  - [4.3 distribution registry 配置(REGISTRY_*)](#43-distribution-registry-配置registry_)
  - [4.4 挂载卷与数据布局](#44-挂载卷与数据布局)
- [5. 生产部署加固](#5-生产部署加固)
- [6. 升级与回滚](#6-升级与回滚)
- [7. 运维操作](#7-运维操作)
- [8. 故障排查](#8-故障排查)
- [9. 已知限制 / 未做项](#9-已知限制--未做项)

---

## 1. 前置准备

- **Docker Engine 20.10+** 和 **Docker Compose v2**
- 至少 **512 MB** 可用内存、**5 GB** 可用磁盘(随镜像增长)
- 一个**对外可达的 HTTPS URL**(生产)或 `localhost:5001`(开发)
- 开发模式下,Docker Daemon 需要信任本地 insecure registry:

  ```json
  // Docker Desktop → Settings → Docker Engine
  {
    "insecure-registries": ["localhost:5001"]
  }
  ```

---

## 2. 快速部署

**A. 本地 build + 跑**(适合二次定制):

```bash
git clone https://github.com/bizjs/Dockery.git dockery && cd dockery
make dev DOCKERY_ADMIN_PASSWORD='change-me-on-first-boot'
```

(`make dev` 包装 `docker compose -f docker-compose.dev.yaml up --build -d`,从源码构建
all-in-one 镜像并整套跑起来;`make dev-logs` / `make dev-down` / `make dev-reset` 管理生命周期。)

**B. 拉 GHCR 镜像**(适合纯部署):

```bash
curl -fLO https://raw.githubusercontent.com/bizjs/Dockery/main/docker-compose.ghcr.yml
curl -fLO https://raw.githubusercontent.com/bizjs/Dockery/main/.env.example
cp -n .env.example .env
chmod 600 .env
```

在 `.env` 填写 `DOCKERY_PUBLIC_URL` 和 `DOCKERY_ADMIN_PASSWORD`。可用 `openssl rand -hex 24` 生成初始密码。Registry 上传签名密钥由容器首次启动时生成并保存到 `/data/config/registry-secret`。[生产变量模板](../.env.example)

将 `<version>` 替换为支持 `DOCKERY_PUBLIC_URL` 的镜像版本。`0.10.1` 等旧版镜像需沿用原部署配置，或在自定义启动配置中把完整的 `REGISTRY_AUTH_TOKEN_REALM` 传入容器。

```bash
docker compose -f docker-compose.ghcr.yml pull
docker compose -f docker-compose.ghcr.yml up -d
```

在宿主机配置 [HTTPS 反向代理](#51-tls-终端)，再用 `admin` 和 `.env` 中的初始密码登录 `https://registry.example.com`。本地开发可访问 `http://localhost:5001`。

---

## 3. 首次启动:会发生什么

容器入口首次生成 32 字节随机值作为 Registry 上传签名密钥，以 `0600` 权限保存到 `/data/config/registry-secret`。以后启动读取同一份文件。

dockery-api 进程按顺序做:

1. **读 `/etc/dockery/config.yaml`**(或 `-conf` 指定的目录)
2. **打开 `/data/db/dockery.db`**,`ent.Schema.Create` 自动建表(users / repo_permissions / audit_log)
3. **加载或生成 Ed25519 密钥**
   - 若 `/data/config/jwt-private.pem` 存在:读进来
   - 否则:`ed25519.GenerateKey` 生成,PKCS#8 写 `jwt-private.pem`(0600)
   - **无论新旧**,每次启动都派生 `jwt-jwks.json`(0644),tmp+rename 原子覆写
4. **`EnsureAdmin`**:users 表为空时,用 `DOCKERY_ADMIN_USERNAME` / `DOCKERY_ADMIN_PASSWORD` 建第一个 admin。
   - 没设密码 → **进程 fatal**,不会随机生成也不会跳过
   - 已有用户 → 忽略 env,走正常启动
5. **HTTP 服务器绑 `127.0.0.1:3001`**(容器内)

registry 进程通过 supervisord 的 priority=20 在 api 之后启动,启动前会**轮询 `/data/config/jwt-jwks.json`**(200 ms × 150 次,~30 s 超时)。

Caddy 最后启动，在容器的 `:5000` 提供统一 HTTP 入口。生产 Compose 将它映射到宿主机的 `5001`。

---

## 4. 配置参数总表

### 4.1 容器环境变量

| 变量 | 生产要求 | 说明 |
|---|---|---|
| `DOCKERY_ADMIN_PASSWORD` | **必填** | Compose 每次解析都要求有值。后端只在用户表为空时用它创建管理员，已有账号可通过 UI 或 `dockery-api user passwd` 改密。 |
| `DOCKERY_PUBLIC_URL` | **必填** | Docker 客户端实际访问的 Dockery 地址，如 `https://registry.example.com`。容器自动追加 `/token`。本地开发默认 `http://localhost:5001`。 |
| `DOCKERY_IMAGE` | 建议固定 | 选择已验证的镜像标签或摘要。默认值为 `ghcr.io/bizjs/dockery:latest`。此变量由 Compose 用来选镜像。 |
| `DOCKERY_ADMIN_USERNAME` | 可选 | 默认 `admin`。仅在用户表为空时生效。 |

容器启动时为 Distribution 和 TagGuard 统一设置 token 地址。Docker 客户端从 `WWW-Authenticate` 响应头读取这个地址。迁移到仓库提供的 Compose 时，在 `.env` 填写 `DOCKERY_PUBLIC_URL`，再重新创建容器。

升级时保留 `.env` 或部署系统中的变量，并继续挂载原来的 `/data`。管理员初始密码应存放在受保护的配置中。其他 Distribution 变量可以按需添加到 Compose 的 `environment`。见 [§4.3](#43-distribution-registry-配置registry_)。

### 4.2 dockery-api YAML 配置

容器内位置:`/etc/dockery/config.yaml`(由 `docker/rootfs/etc/dockery/config.yaml` 烘焙到镜像里)。

YAML 配置直接填写实际值。升级前，把自定义配置中的 `${key}` 或 `${key:default}` 替换成原先解析出的值。SQLite 连接串、签名密钥、JWKS 或 Webhook 密钥的路径中如果还留有占位符，API 会在打开存储前报错并指出对应的字段。

**覆盖方式**:挂你自己的 config.yaml 到容器:

```yaml
# docker-compose.override.yml
services:
  dockery:
    volumes:
      - ./my-config.yaml:/etc/dockery/config.yaml:ro
```

**完整字段表**:

| 路径 | 类型 | 默认 | 作用 |
|---|---|---|---|
| `server.http.network` | string | `tcp` | 绑定协议 |
| `server.http.addr` | string | `127.0.0.1:3001` | 容器内监听地址(Caddy 代理到这里) |
| `server.http.timeout` | duration | `5s` | HTTP handler 超时 |
| `data.database.driver` | string | `sqlite` | 目前只支持 sqlite(modernc) |
| `data.database.source` | string | 容器: `file:/data/db/dockery.db?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)` | DSN;pragma 里 WAL 日志模式 + 外键约束 + busy_timeout 建议保留 |
| `dockery.keystore.private_path` | string | `/data/config/jwt-private.pem` | Ed25519 私钥路径,单一真源 |
| `dockery.keystore.jwks_path` | string | `/data/config/jwt-jwks.json` | registry 验签用的 JWKS(由私钥每次启动派生) |
| `dockery.token.issuer` | string | `dockery-api` | **必须**等于 registry `auth.token.issuer` |
| `dockery.token.audience` | string | `dockery` | **必须**等于 registry `auth.token.service` |
| `dockery.token.ttl_seconds` | int | `300` | 每次 `/token` 签发的 JWT 生命期(秒);建议保持 5 分钟 |
| `dockery.token.public_url` | string | `""` | 单独启动 Go API 时的回退地址，环境变量优先。全部留空时 TagGuard 从请求推导。 |
| `dockery.admin.username` | string | `admin` | 首启 admin 名(env 优先) |
| `dockery.admin.password` | string | `""` | 首启 admin 密码(env 优先,**不建议写这里**) |
| `dockery.session.ttl_hours` | int | `168` | UI 会话有效期(小时),默认 7 天 |
| `dockery.session.cookie_name` | string | `dockery_session` | HttpOnly cookie 名 |
| `dockery.session.cookie_secure` | bool | `false` | **生产 HTTPS 必须改 true**,否则 cookie 走 HTTP |
| `dockery.gc.supervisorctl_bin` | string | `/usr/bin/supervisorctl` | 只有自定义镜像才需要改 |
| `dockery.gc.supervisord_conf` | string | `/etc/supervisord.conf` | 同上 |
| `dockery.gc.registry_bin` | string | `/usr/local/bin/registry` | 同上 |
| `dockery.gc.registry_conf` | string | `/etc/docker/registry/config.yml` | 同上 |
| `dockery.gc.service_name` | string | `registry` | supervisord `[program:registry]` 的 name |
| `dockery.gc.delete_untagged` | bool | `true` | GC 时顺便清理无 tag 的 manifest(强烈推荐保持 true) |
| `dockery.gc.registry_root_dir` | string | `/data/registry` | distribution `storage.filesystem.rootdirectory` 的镜像;GC 后扫这个目录删空 repo |
| `dockery.gc.prune_empty_repos` | bool | `true` | 是否在 GC 后清理"零 tag 但还挂着的 repo 目录"(distribution 自己不删,catalog 里会一直看到僵尸项) |
| `dockery.gc.timeout_seconds` | int | `1800` | 单次 GC 全流程硬超时;超大仓库要调高 |

### 4.3 distribution registry 配置(`REGISTRY_*`)

distribution 有**原生** env 替换机制:`REGISTRY_<A>_<B>_<C>=v` → `config.yml` 中 `a.b.c = v`。容器 yaml 基线在 `docker/rootfs/etc/docker/registry/config.yml`,任何字段都可覆盖。

**最常改的**:

| 变量 | 默认 | 作用 |
|---|---|---|
| `REGISTRY_AUTH_TOKEN_REALM` | 由 `DOCKERY_PUBLIC_URL` 派生 | 兼容覆盖。通过自定义部署配置显式传入容器时优先，值为完整 token 地址，如 `https://registry.example.com/token`。 |
| `REGISTRY_HTTP_SECRET` | 从 `/data/config/registry-secret` 加载 | 可选覆盖。自定义部署显式传入容器时优先使用该值，磁盘上的密钥可供之后的默认启动继续使用。 |
| `REGISTRY_LOG_LEVEL` | `info` | `debug` / `info` / `warn` / `error` |
| `REGISTRY_STORAGE_FILESYSTEM_ROOTDIRECTORY` | `/data/registry` | 默认 OK;容器外挂 volume |
| `REGISTRY_STORAGE_DELETE_ENABLED` | `true` | 必须为 true,否则 UI 删除不工作 |

**切到对象存储**(示例,S3):

```yaml
environment:
  REGISTRY_STORAGE: s3
  REGISTRY_STORAGE_S3_REGION: us-east-1
  REGISTRY_STORAGE_S3_BUCKET: my-registry
  REGISTRY_STORAGE_S3_ACCESSKEY: AKIA...
  REGISTRY_STORAGE_S3_SECRETKEY: ...
```

切后端后 `/data/registry/` volume 只剩空目录,别急着删 — 想回滚得留着旧 blob。

**⚠️ 不要动这几个**:

| 变量 | 原因 |
|---|---|
| `REGISTRY_HTTP_ADDR` | Caddy 固定反代 `127.0.0.1:5001` |
| `REGISTRY_AUTH_TOKEN_ISSUER` | 改就必须同步改 `dockery.token.issuer`,否则验签失败 |
| `REGISTRY_AUTH_TOKEN_SERVICE` | 同上,对应 `dockery.token.audience` |
| `REGISTRY_AUTH_TOKEN_JWKS` | 固定 `/data/config/jwt-jwks.json`,和 keystore 输出路径绑死 |

### 4.4 挂载卷与数据布局

**一个 volume,一个备份点**:

```
/data/
├── registry/              镜像 blob(filesystem driver 下)
├── db/
│   └── dockery.db         SQLite 主库 — users / repo_permissions / audit_log
└── config/
    ├── jwt-private.pem    Ed25519 私钥(0600)— 单一真源
    ├── jwt-jwks.json      派生的 JWKS(每次启动覆写)
    └── registry-secret    Registry 上传签名密钥(0600)
```

**备份 = `/data/` 整包打 tar**。任何时候只要保住:
- `db/dockery.db` → 用户、权限、审计日志都还在
- `config/jwt-private.pem` → 已签出去的 token 仍然能验(虽然 5 分钟就过期,但避免用户被迫重登)
- `config/registry-secret` → Registry 重启后可以继续校验之前的上传状态
- `registry/` → 镜像本身

没 `jwt-private.pem` 就等于 registry 的信任根丢了 — 所有在途 token 作废,用户被迫全员重新 `docker login`。

---

## 5. 生产部署加固

### 5.1 TLS 终端

内置 Caddy 在容器的 `:5000` 提供 HTTP，生产 Compose 发布宿主机的 `5001` 端口。同机部署 Caddy、nginx 或 Traefik 时，可将端口映射设为 `127.0.0.1:5001:5000`，由前置代理对外提供 HTTPS，并将请求转发到 `127.0.0.1:5001`。以下 Caddy 示例需要将域名解析到宿主机，并开放 TCP 80 和 443。

```caddyfile
registry.example.com {
    reverse_proxy 127.0.0.1:5001
}
```

内置 Caddy 默认信任内网及回环前置代理（`DOCKERY_TRUSTED_PROXIES=private_ranges`，覆盖 Docker 网桥如 `172.16.0.0/12`、`10.0.0.0/8`、`192.168.0.0/16` 与 `127.0.0.1`），会自动从前置代理传递的 `X-Forwarded-For` 中解析真实客户端 IP 写入审计日志。如需收窄范围（例如仅信任特定代理 IP/CIDR），可设置环境变量 `DOCKERY_TRUSTED_PROXIES`。

前置代理在另一台主机时，可将端口映射绑定到代理可达的私有地址，并用防火墙限制访问。前置代理也运行在 Docker 容器里时，可以通过共享网络访问 `dockery:5000`。

为 HTTPS 登录启用 Secure Cookie 时，先从当前容器复制完整配置，将其中的 `dockery.session.cookie_secure` 改为 `true`。

```bash
docker cp dockery:/etc/dockery/config.yaml ./dockery-config.yaml
```

将文件挂到生产 Compose 相应服务的 `volumes` 下，保留 `/data` 挂载。

```yaml
volumes:
  - dockery-data:/data
  - ./dockery-config.yaml:/etc/dockery/config.yaml:ro
```

运行 `docker compose -f docker-compose.ghcr.yml up -d` 使配置生效。之后通过 HTTPS 域名登录 UI。

### 5.2 日志 & 监控

- **registry 日志**:`REGISTRY_LOG_LEVEL=info` 足够;排错时临时切 `debug`
- **Prometheus** 指标位于容器内的 `127.0.0.1:5002/metrics`。可用 `docker exec dockery wget -qO- http://127.0.0.1:5002/metrics` 查看。对外采集时，应通过受访问控制的入口提供指标。

- **dockery-api 日志**使用 Go `slog` 输出到 stdout，可通过 `docker logs dockery` 查看。

### 5.3 备份

最低频率:**每日 cron**:

```bash
# /etc/cron.daily/dockery-backup
#!/bin/sh
set -e
SNAP=/var/backups/dockery-$(date +%F).tgz
docker exec dockery sqlite3 /data/db/dockery.db '.backup /tmp/db.bak'   # 在线安全备份
docker run --rm -v dockery_dockery-data:/data -v /var/backups:/out \
  alpine tar czf /out/dockery-$(date +%F).tgz -C /data .
```

测过才算有备份 — 每月跑一次 restore 演练。

### 5.4 资源限制

```yaml
services:
  dockery:
    deploy:
      resources:
        limits:
          cpus: '2'
          memory: 2G
        reservations:
          memory: 256M
```

---

## 6. 升级与回滚

替换旧版生产 Compose 前，按 [§4.1](#41-容器环境变量) 补齐必填变量，并确认前置代理可以访问 [端口绑定](#51-tls-终端)。后续升级时，将 `DOCKERY_IMAGE` 更新为目标版本，保留 `/data` 让容器继续使用已有密钥。

如果旧容器通过环境变量设置过 `REGISTRY_HTTP_SECRET`，可在升级前把旧值导入持久文件，避免切换上传签名密钥。以下命令从运行中的旧容器读取变量，已有持久文件时会停下。

```bash
docker exec dockery sh -euc '
  : "${REGISTRY_HTTP_SECRET:?set in the existing container}"
  umask 077
  mkdir -p /data/config
  set -C
  printf "%s\n" "$REGISTRY_HTTP_SECRET" > /data/config/registry-secret
'
```

直接升级且卷里还没有这个文件时，容器会生成新值。仍在进行的旧上传可能需要重新推送。

**升级**:

```bash
docker compose -f docker-compose.ghcr.yml pull
docker compose -f docker-compose.ghcr.yml up -d    # 重建 dockery 容器
```

SQLite schema 会自动 migrate（`ent.Schema.Create` 幂等且默认只增不删）。首次升级到支持动态设置的版本时只新增空的 `system_settings` 表；`registry.prevent_tag_overwrite` 缺失时业务使用默认 false，`registry.tag_overwrite_exclusions` 缺失时使用空列表，启动不会写默认行。只有管理员实际修改时才创建或更新对应 key。两项策略在事务中更新，主开关的 version 作为整个策略的乐观锁版本。旧版保存的 boolean 开关值无需转换即可读取，旧用户、权限、审计和仓库元数据不会被改写，重复启动也不会制造配置记录。密钥持久化在 volume,升级不丢。

**回滚**:

```bash
export DOCKERY_IMAGE=ghcr.io/bizjs/dockery:0.8.0
docker compose -f docker-compose.ghcr.yml up -d
```

`DOCKERY_IMAGE` 就是 `docker-compose.ghcr.yml` 里用来拉镜像的变量,不指定就是 `:latest`。**生产请锁版本**(如 `:0.9.0`,镜像 tag 不带 `v` 前缀),不要跟 `:latest`。

**schema 降级**：ent auto-migrate 只加不删，旧版本会忽略不认识的 `system_settings` 表，表和值仍保留。但功能不会随数据库一起降级兼容：若保护开启后回滚到没有 TagGuard 的旧镜像，旧版本期间会重新允许覆盖；再次升级会恢复保存的开启状态。正常回滚前应先到 Settings 关闭开关。其它不兼容字段变更会在 release note 明确标注，届时 restore 备份再启老版本。

---

## 7. 运维操作

### 7.1 用户与权限

**Web UI**(管理员菜单 → Manage users):创建 / 改角色 / 改密 / 禁用 / 删除 / 管理 repo 模式。

**账号应急恢复**。无法登录 Web UI 时，在 Dockery 容器中查看账号，以实际管理员用户名替换示例中的 `admin`，再按提示重置密码。

```bash
docker exec dockery dockery-api -conf /etc/dockery user list
docker exec -it dockery dockery-api -conf /etc/dockery user passwd admin
```

系统会拒绝删除、禁用或降权最后一个启用的管理员，也会拒绝用户删除或禁用自己的账号。

### 7.2 垃圾回收

**Web UI**(管理员菜单 → Maintenance)点按钮即可。流程:
1. 设维护 flag,UI 的镜像删除立刻返 503
2. `supervisorctl stop registry`
3. `registry garbage-collect --delete-untagged /etc/docker/registry/config.yml`
4. **扫 `/data/registry/docker/registry/v2/repositories/`**,删除没有任何 tag 的 repo 目录,再 rmdir 空的 namespace 父目录
5. `supervisorctl start registry`
6. 清 flag,写 `gc.completed` 审计

第 4 步是必要的兜底 — distribution 的 `garbage-collect` 只清 blob 和 orphan manifest,不会删 repo 目录,否则 `/v2/_catalog` 会一直列着一堆零 tag 的"僵尸" repo。用 S3 等非文件系统后端时关掉 `dockery.gc.prune_empty_repos`。

期间 docker push/pull 会**失败**,因为 registry 本身停了 — 挑低谷时段跑。

超大仓库可调高 `dockery.gc.timeout_seconds`(默认 1800)。

### 7.3 审计日志

Web UI(管理员菜单 → Audit log)按 actor / action / 时间段过滤,可展开看 JSON detail。覆盖 17 种动作:token / auth / user / permission / image / gc。

HTTP 直接查也行:

```bash
curl -b cookie.txt 'https://registry.example.com/api/audit?action=token.denied&limit=50'
```

---

## 8. 故障排查

| 症状 | 原因 / 排查 |
|---|---|
| Compose 报 `required variable ... is missing a value` | 检查 `.env` 或部署环境中是否提供了 §4.1 的必填变量 |
| `docker login` 超时 | 检查 `DOCKERY_PUBLIC_URL` 或 `REGISTRY_AUTH_TOKEN_REALM` 对应的域名、DNS 和防火墙设置 |
| `docker push` 401 `invalid_token` | `dockery.token.issuer` / `audience` 和 registry `auth.token.issuer` / `service` 不一致;**或** `jwt-jwks.json` 丢了(重启 api 会自动重建) |
| 启动后 registry 进程一直 "RESTARTING" | jwt-jwks.json 30 s 内没出现 → 看 `docker logs dockery | grep dockery-api`,十有八九 DB 打不开(volume 权限)或 admin 密码没设 |
| UI 登录后立刻又被踢回登录页 | 启用 `cookie_secure: true` 后通过 HTTPS 域名访问 UI，并检查浏览器是否接收了会话 Cookie |
| 删镜像 UI 返 503 "registry is in maintenance" | 有 GC 在跑,等它结束(Maintenance 页可以看状态) |
| GC 提示 "already in progress" | 上一次 GC 卡住了;`docker exec dockery supervisorctl status` 看 registry 是不是 STOPPED,手动 `start registry` 后 volume 里删掉 `/run/dockery-gc.lock`(若存在)再重试 |
| SQLite "database is locked" | 并发大 / volume 在网络盘上;确认 volume 是本地磁盘,不要放 NFS |
| 首次启动 fatal `admin password required` | 设 `DOCKERY_ADMIN_PASSWORD` 再启动 |

查日志:

```bash
docker logs dockery                           # 全部
docker logs dockery | grep dockery-api        # 后端
docker logs dockery | grep registry           # upstream
docker exec dockery supervisorctl status      # 三个进程状态
```

---

## 9. 已知限制 / 未做项

v0.1 明确不做:

- ❌ 内置 TLS / Let's Encrypt 自动证书 — 请在前面放 nginx/Caddy/traefik
- ❌ 密钥轮换 UI(`/api/admin/rotate-signing-key` 后端是 stub) — 要轮换目前只能手动删 `jwt-private.pem` 后重启容器,这会让所有已签 token 立即失效,用户重登(正式的轮换端点在 M4 路线图)
- ❌ 镜像扫描 / cosign 签名 / 复制 / 多租户 / HA — 不在 v0.1 范围
- ❌ Session 持久化 — 目前进程内存 store,**dockery-api 重启 = 所有 UI 用户被强制重登**(docker CLI 不受影响,token 是独立的)
- ⚠️ `REGISTRY_STORAGE_MAINTENANCE_READONLY` 我们不用 — GC 改走 supervisorctl 停 registry 更彻底

如果你的场景卡在上面某条,开 issue 讨论优先级。
