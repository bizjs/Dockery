# Dockery — API

Go 1.25 backend for [Dockery](../../). Single static binary (`dockery-api`) that:

- terminates `/api/*` for the Web UI (session-based auth, user/permission CRUD, registry proxy),
- serves Docker CLI's token realm at `/token` (Basic Auth → scoped Ed25519 JWT),
- boots the Ed25519 keystore + SQLite on first start, derives the JWKS file the distribution registry consumes via `auth.token.jwks`.

## Stack

- [Echo v5](https://echo.labstack.com/) — HTTP routing and middleware
- [go-playground/validator](https://github.com/go-playground/validator) — request validation
- [ent](https://entgo.io/) + [modernc.org/sqlite](https://pkg.go.dev/modern.org/sqlite) — ORM on pure-Go SQLite (no CGO; static binary)
- [golang-jwt/jwt/v5](https://github.com/golang-jwt/jwt) + `crypto/ed25519` — registry token signing
- [google/wire](https://github.com/google/wire) — DI
- `golang.org/x/crypto/bcrypt` — password hashing

## Common commands

```bash
make init              # download Go dependencies
make ent               # regenerate ent after schema edits
make wire              # regenerate dependency wiring
make run               # run the API on :5001 with ./configs
go test ./...          # API package tests

# Emergency account recovery without starting the HTTP server
go run ./cmd/api -conf ./configs user list
go run ./cmd/api -conf ./configs user passwd admin
```

Use the administrator's actual username for `user passwd`. Manage accounts and repository permissions in the Web UI.

Run `make test-integration` and `make test-e2e` from the repository root. See [test setup](../../tests/README.md).

## Routes (`internal/server/routes.go`)

Grouped by auth requirement:

- **Public** (no session): `GET /healthz` · `GET /readyz` · `GET /ping` · `GET /token`
- **Login**: `POST /api/auth/login` starts an in-memory session and sends the session cookie.
- **Session required**: `/api/auth/{logout,me}`, `/api/users/{id}/password` (self-or-admin), `/api/registry/{catalog,tags,manifests,blobs}`
- **Session + admin**: `/api/users/*` CRUD, `/api/users/{id}/permissions`, `/api/permissions/{id}`, `/api/admin/{gc,rotate-signing-key}`, `/api/audit`

Web API handlers return the `{code,message,data}` envelope. The `/token` endpoint and TagGuard use the native Docker Registry response formats.

## Config (`configs/config.yaml`)

```yaml
server:
  http:
    addr: 0.0.0.0:5001
data:
  database:
    driver: sqlite
    source: file:./data/dockery.db?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)
dockery:
  keystore: { private_path: ./data/jwt-private.pem, jwks_path: ./data/jwt-jwks.json }
  token: { issuer: dockery-api, audience: dockery, ttl_seconds: 300 }
  admin: { username: admin, password: '' } # or set DOCKERY_ADMIN_PASSWORD env
  session: { ttl_hours: 168, cookie_name: dockery_session, cookie_secure: false }
```

Pass a YAML file or a config directory to `-conf`. Directory files are loaded in filename order. The image uses `/etc/dockery/config.yaml`, stores persistent files under `/data`, and binds to `127.0.0.1:3001`.

Set literal values in the config files. When upgrading a config that uses `${key}` or `${key:default}`, replace the placeholders with their resolved values. A placeholder in the SQLite source or a key or secret file path stops startup before storage is opened.

Web API requests that bind a body accept up to 1 MiB and return HTTP 413 above that limit. Registry callbacks and manifest uploads enforce their own limits.
