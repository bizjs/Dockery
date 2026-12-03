# Dockery regression tests

Run these commands from the repository root.

```sh
make test-integration

pnpm --dir tests/e2e install --frozen-lockfile
pnpm --dir tests/e2e exec playwright install chromium
make test-e2e
```

On Linux, add `--with-deps` to the Playwright install command if Chromium's system libraries are missing. E2E expects a local Docker daemon. The suite publishes a temporary loopback port, uses throwaway Docker credentials, and removes its container, anonymous volume, and fixture tags on exit. To test an existing local image, use `cd tests && DOCKERY_E2E_IMAGE=dockery:your-tag go test ./e2e -count=1 -v -timeout=10m`.

| Feature | Integration | E2E |
| --- | --- | --- |
| Startup and recovery | Admin bootstrap, restart, legacy SQLite schema upgrade, invalid stored policy and signing config, `user list`, `user passwd`, health, readiness | Image startup, Caddy routing, private callback blocked, persistent registry secret and data |
| Login and accounts | Session lifecycle, route permissions, user CRUD, password changes, disabled and last-admin checks | Browser login, session and language persistence, admin page denied for a reader, password change, logout, user creation and deletion |
| Repository authorization | Permission CRUD, catalog filtering, wildcard and multi-scope Docker tokens, challenge realms, JWKS and key persistence, expired JWT rejection | Browser grants a repo pattern, Docker reader can pull and push is denied |
| Registry | Multi-segment names, tags, details, manifests, blobs, delete and immediate overview refresh, sorting parity for restricted and unrestricted users | Real Docker push and pull, digest verification, browser tag details and delete, updated catalog count, debounced search and bookmarked pagination |
| Webhooks and cache | Authenticated notifications, replay suppression, burst refresh, recovery after upstream failures, representative tags, startup reconciliation across Registry pages | Distribution delivers callbacks and the catalog API reports the new pull count |
| Policy and maintenance | Legacy policy persistence, policy changes during writes, concurrent manifest writes, upstream HEAD and PUT failures, GC exclusivity, restart after failure and cache resync | TagGuard rejects a different digest and accepts the same digest, browser validates exceptions, handles policy conflict and loss of connectivity, and runs real GC |

Integration starts the built API binary with real configuration, routing, authentication and temporary SQLite. Distribution HTTP responses and GC subprocesses use fixtures. E2E starts the production Dockerfile output and runs the Docker CLI and Chromium against its public port. Signing-key rotation is a placeholder and currently has an HTTP 501 contract check.
