# Dockery

Self-hosted Docker Registry — **Distribution v3.1.0 + React UI + accounts/permissions + single image**. One container runs the registry, API, and Web UI behind a single Caddy port. For small teams and individuals who don't want Harbor.

[中文](./README.md) · [Deployment guide (CN)](./docs/deployment.md) · [Design doc (CN)](./docs/dockery-design.md) · [Changelog](./CHANGELOG.md)

## Features

- 📦 Push / pull / browse OCI + Docker v2 images
- 🔐 CLI + Web UI share one user store; three roles (`admin` / `write` / `view`) with per-user glob repo patterns
- 🔑 Ed25519-signed short-lived registry JWTs (5 min default, verified by registry via JWKS)
- 🛡️ Dynamically configurable tag overwrite protection (off by default)
- 🌐 React 19 UI: login, route guards, user & permission management, password change
- 🐳 Single image, single port, SQLite + filesystem blob storage; back up `/data`

**Out of scope for v0.1:** image scanning, cosign signing, replication, multi-tenancy, HA, pull-through cache.

## Screenshots

<table>
<tr>
<td colspan="2" valign="top" align="center"><img src="./docs/screenshots/02-catalog.png" alt="Catalog" /><br/><sub>Catalog — all repositories at a glance, with search</sub></td>
</tr>
<tr>
<td width="50%" valign="top"><img src="./docs/screenshots/03-tag-list.png" alt="Tag list" /><br/><sub>Tag list — sort, bulk multi-select, multi-arch badge, pagination</sub></td>
<td width="50%" valign="top"><img src="./docs/screenshots/04-tag-detail.png" alt="Tag detail" /><br/><sub>Tag detail drawer — pull command, config, layer history, per-arch digests</sub></td>
</tr>
<tr>
<td valign="top"><img src="./docs/screenshots/05-admin-users.png" alt="Users" /><br/><sub>Users — roles, enable/disable, per-user repo glob patterns</sub></td>
<td valign="top"><img src="./docs/screenshots/06-admin-maintenance.png" alt="Maintenance / GC" /><br/><sub>Maintenance — trigger garbage collection to reclaim orphan blobs</sub></td>
</tr>
<tr>
<td valign="top"><img src="./docs/screenshots/07-admin-audit.png" alt="Audit log" /><br/><sub>Audit log — login / token / admin events, filterable by actor / action / time</sub></td>
<td valign="top"><img src="./docs/screenshots/01-login.png" alt="Login" /><br/><sub>Login</sub></td>
</tr>
</table>

## Quick start

```bash
# Docker Desktop → Settings → Docker Engine: "insecure-registries": ["localhost:5001"]
make dev DOCKERY_ADMIN_PASSWORD='change-me'   # build the image locally and start the full stack
open http://localhost:5001      # log in as admin / change-me
```

`DOCKERY_ADMIN_PASSWORD` takes effect when the API creates the initial admin. Terminate production TLS at a reverse proxy. [TLS setup (CN)](./docs/deployment.md#51-tls-终端)

### Push an image

```bash
docker login localhost:5001
docker tag hello-world localhost:5001/demo/hello:1
docker push localhost:5001/demo/hello:1
```

## Run in production

Deploy the prebuilt image and pin a tested tag or digest. The built-in Caddy serves HTTP. The examples bind its port to the host's loopback address so a reverse proxy on the same host can terminate TLS. [Image repository](https://github.com/bizjs/Dockery/pkgs/container/dockery) · [TLS setup (CN)](./docs/deployment.md#51-tls-终端)

### Option A — `docker run`

```bash
docker run -d \
  --name dockery \
  --restart unless-stopped \
  -p 127.0.0.1:5001:5000 \
  -v /srv/dockery:/data \
  -e DOCKERY_ADMIN_PASSWORD \
  -e DOCKERY_PUBLIC_URL='https://registry.example.com' \
  'ghcr.io/bizjs/dockery:<version>'
```

Export `DOCKERY_ADMIN_PASSWORD` before running the command. Use your hostname and an image tag that supports `DOCKERY_PUBLIC_URL`. [Deployment guide (CN)](./docs/deployment.md#2-快速部署)

`-v /srv/dockery:/data` bind-mounts a host directory — recommended in production for easy backup. A named volume (`-v dockery-data:/data`) is fine for a quick try. See [Storage](#storage--data-common).

### Option B — `docker compose`

Run `cp -n .env.example .env` next to `docker-compose.ghcr.yml`. Set the admin password and `DOCKERY_PUBLIC_URL`. Pin the image with `DOCKERY_IMAGE`. [Production environment template](./.env.example) · [Deployment guide (CN)](./docs/deployment.md#2-快速部署)

```bash
docker compose -f docker-compose.ghcr.yml pull
docker compose -f docker-compose.ghcr.yml up -d
```

The API uses the initial admin password only when the users table is empty. Dockery generates the registry upload signing secret on first boot and reuses `/data/config/registry-secret` across restarts and upgrades.

## User & permission management

**Web UI (admin menu → Manage users)** — create users, edit role, reset password, enable/disable, delete, and manage per-user repo patterns in a drawer for `write` / `view` accounts. Users with the `view` role don't see the tag-delete button. Everyone can self-service password change via the avatar menu.

**Account recovery.** If you cannot sign in to the Web UI, use the CLI to find the administrator account and reset its password. These commands access the database directly and work without the HTTP server. The example uses `admin` as the username.

```bash
docker exec dockery dockery-api -conf /etc/dockery user list
docker exec -it dockery dockery-api -conf /etc/dockery user passwd admin
```

Deleting or demoting the last admin is refused.

## Tag overwrite protection

Admins can switch **Settings → Registry → Tag overwrite protection** at runtime without restarting services. It is off by default so upgrades preserve existing CI behavior. An empty database uses that default without inserting a setting row; shared SQLite `system_settings` keys are created or updated only after an administrator actually changes the policy. When enabled, creating a tag and re-pushing the same digest remain valid, while moving an existing tag to a different digest returns a registry-native `409 DENIED`. Exact tag names such as `latest` can be added to an overwrite-exception list when rolling tags are required; the list is empty by default and does not accept wildcards. A deleted tag name may also be reused.

## Configuration

### Environment

**Required by the production Compose file**

| Variable | Notes |
|---|---|
| `DOCKERY_ADMIN_PASSWORD` | Initial admin password. The API uses it when the users table is empty. |
| `DOCKERY_PUBLIC_URL` | Public HTTPS base URL that Docker clients can reach. Dockery appends `/token`. |

**Other production settings**

| Variable | Default | Notes |
|---|---|---|
| `REGISTRY_AUTH_TOKEN_REALM` | Derived from `DOCKERY_PUBLIC_URL` | Legacy override for a full token URL, such as `https://registry.example.com/token`. Takes precedence when passed explicitly to the container in a custom deployment. |
| `DOCKERY_ADMIN_USERNAME` | `admin` | First-boot admin username. Only used when the users table is empty. |
| `DOCKERY_IMAGE` *(Compose only)* | `ghcr.io/bizjs/dockery:latest` | Pin a tested tag or digest. |

**Other** (advanced)

| Variable | Notes |
|---|---|
| `REGISTRY_HTTP_SECRET` | Optional upload signing secret override. When passed to the container in a custom deployment, it takes precedence over the persisted secret. |
| `REGISTRY_STORAGE_*` | Forwarded verbatim to distribution. Switch blob backend to S3 / OSS / Azure, etc. See [distribution configuration](https://distribution.github.io/distribution/about/configuration/). |
| Any other `REGISTRY_*` | `REGISTRY_<SECTION>_<FIELD>` is consumed by distribution (log level, HTTP headers, etc.). |
| `DOCKERY_OTEL_ENDPOINT` | OTLP/HTTP endpoint for telemetry, e.g. `http://jaeger:4318`. **Unset by default → telemetry disabled.** distribution v3 otherwise tries to POST traces to `localhost:4318` and floods the log with `connection refused`; the Dockerfile pins `OTEL_SDK_DISABLED=true` to silence that, and the registry wrapper flips it back on + exports `OTEL_EXPORTER_OTLP_ENDPOINT` only when this var is set. |

Token TTL, issuer, session cookies etc. live in `docker/rootfs/etc/dockery/config.yaml` (baked into the image). To customize, mount your own over `/etc/dockery/`.

### Storage — `/data` (common)

All persistent state lives under a single container path, `/data`. In production, **bind-mount a host directory** onto it so backups and inspection are just filesystem operations:

```bash
-v /srv/dockery:/data      # docker run
```

```yaml
# docker-compose.*.yml — replace the named volume
volumes:
  - /srv/dockery:/data
```

Named Docker volumes (as in the quick-start examples) also work and are fine for single-host setups, but a host path is easier to back up, snapshot, and migrate.

Layout inside `/data`:

```
/data/
├── registry/          image blobs (filesystem driver, default)
├── db/dockery.db      SQLite (users / repo_permissions / audit_log)
└── config/
    ├── jwt-private.pem  Ed25519 private key (0600) — single source of truth
    ├── jwt-jwks.json    JWKS derived from the private key on every boot
    └── registry-secret  Registry upload signing secret (0600)
```

**Back up `/data` as a whole.** Lose `jwt-private.pem` → all issued tokens are void; lose `dockery.db` → user table reset.

> Switching blob storage to S3 / OSS / Azure via `REGISTRY_STORAGE_*` only moves `registry/`. `db/` and `config/` still need `/data` mounted.

## Architecture

```
           external :5001 (host → :5000 container)
                       │
                   [ Caddy ]
    ┌────────────┬────────┬────────────┐
    │            │        │            │
   / static   /token   /api/*       /v2/*
    │            │        │            │
 web-ui    dockery-api :3001   distribution :5001
                 ▲                    ▲
                 └── manifest PUT ────┘  other /v2/* requests stay direct
                 │                    ▲
                 ├── SQLite           │
                 ├── jwt-private.pem  │
                 └── jwt-jwks.json ───┘  registry verifies via JWKS
```

Three in-container processes managed by supervisord. Full design in [`docs/dockery-design.md`](./docs/dockery-design.md) (Chinese).

## Local development

```bash
# Full stack (API + Registry + Caddy on host port :5001, built from source)
make dev DOCKERY_ADMIN_PASSWORD='change-me'

# Frontend with hot reload (:5173; /api /token /v2 all proxy to :5001)
cd apps/web-ui && pnpm install && pnpm dev
```

For Go-only iteration you can also run the api bare-metal with
`cd apps/api && make run` (also binds :5001 — use it *instead of* `make dev`, not alongside).

## Release

Push a `v*` tag → GitHub Actions builds and pushes `ghcr.io/<owner>/<repo>:<version>` and `:latest` (linux/amd64 + linux/arm64). One image, no `-ui` split.

## Acknowledgments

- [`distribution/distribution`](https://github.com/distribution/distribution) — the registry protocol implementation Dockery embeds.
- [`joxit/docker-registry-ui`](https://github.com/joxit/docker-registry-ui) — referenced for UX patterns while designing Dockery's catalog and tag views (layout, size formatting, manifest-detail flows). Dockery reimplements them from scratch in React 19 on top of its own auth-aware `/api/registry/*` endpoints.

## License

See [LICENSE](LICENSE). Contributions welcome — please open an issue or discussion first for larger changes.
