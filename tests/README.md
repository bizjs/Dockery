# Dockery regression tests

Run these commands from the repository root.

```sh
make test-integration

pnpm --dir tests/e2e install --frozen-lockfile
pnpm --dir tests/e2e exec playwright install chromium
make test-e2e
```

`make test-integration` streams each test and subtest as it runs, followed by its result and duration. If a test fails, the fixture also prints its API log.

On Linux, add `--with-deps` to the Playwright install command if Chromium's system libraries are missing. E2E expects a local Docker daemon. The suite publishes a temporary loopback port, uses throwaway Docker credentials, and removes its container, anonymous volume, and fixture tags on exit. To test an existing local image, use `cd tests && DOCKERY_E2E_IMAGE=dockery:your-tag go test ./e2e -count=1 -v -timeout=10m`.

| Feature | Integration | E2E |
| --- | --- | --- |
| Startup and recovery | First boot, restart, legacy SQLite schema migration, invalid stored policy and signing config, recovery CLI success and failure, health, readiness | Image startup and Caddy routing, private callback blocked at the public port, token realm and Registry HTTP secret overrides |
| Login and accounts | Direct login, cookie attributes, session invalidation after logout or restart, authorization after a role or account change, user CRUD, bcrypt byte limit, concurrent demotions, rollback of failed account updates and deletions | Browser login, session and language persistence, admin page denied for a reader, password change, logout, user creation and deletion |
| Repository authorization | Permission CRUD and conflicts, catalog filtering, wildcard and multi-scope Docker tokens, challenge realms, JWKS and key persistence, expired JWT rejection | Browser grants a repo pattern, Docker reader can pull and push is denied |
| Registry | Multi-segment names, manifests and config blobs, multi-platform and partial tag details, shared-digest tag deletion, cache preservation on failed deletion, sorting and paging for restricted and unrestricted users | Docker push and pull, digest verification, blob upload resumes across restart using the persisted Registry HTTP secret, browser tag details and deletion, updated catalog count, search and pagination |
| Webhooks and cache | Authenticated notifications, malformed and oversized bodies, replay suppression, burst refresh, recovery after upstream failures, representative tags, paginated startup reconciliation | Distribution delivers callbacks and the catalog API reports the new pull count |
| Policy and maintenance | Legacy policy persistence, concurrent manifest writes, policy changes during writes, invalid or oversized manifests, upstream HEAD and PUT failures, exclusive GC, restart failure, caller cancellation, cleanup options and cache resync | TagGuard rejects a different digest and accepts the same digest, browser validates exceptions and handles policy conflict and loss of connectivity, production image runs Registry GC |
| Audit | Case-insensitive actor substring, exact action, inclusive time range, stable pagination, invalid queries, success and failure records | Browser displays completed Registry GC in the audit log |

Integration starts the built API binary with real configuration, routing, authentication and temporary SQLite. Distribution HTTP responses and GC subprocesses use fixtures. E2E starts the production Dockerfile output with the default filesystem storage and runs the Docker CLI and Chromium against its public port. External object stores and TLS termination sit outside this E2E setup. Signing-key rotation currently has an HTTP 501 contract check.

Collect statement coverage from the API subprocesses with a fresh output directory.

```sh
coverage_dir=$(mktemp -d)
DOCKERY_TEST_COVERAGE_DIR="$coverage_dir" make test-integration
go run cmd/covdata percent -i="$coverage_dir"
```
