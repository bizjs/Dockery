# Dockery development guidelines

Use the [design document](docs/dockery-design.md) for architecture and API contracts, and the [deployment guide](docs/deployment.md) for runtime configuration.

## Local development and data safety

- Run `make dev` from the repository root for the full stack or `make run` from `apps/api/` for Go-only work. Both bind port `5001`. Set `DOCKERY_ADMIN_PASSWORD` when initializing a fresh Go-only database.
- Stop the stack with `make dev-down` to keep its data. Only run `make dev-reset` or delete persistent volumes when the user explicitly authorizes data removal.
- Keep passwords, tokens, session cookies, and signing keys out of logs and test reports. Never print the admin password in `make dev` output.
- In `apps/web-ui/`, use the pnpm version pinned in `package.json`. Run `pnpm install --frozen-lockfile` and `pnpm dev` for hot reload. Vite serves port `5173` and proxies `/api`, `/token`, and `/v2` to port `5001`.

## Verification

Combine all applicable rows from the [CI workflow](.github/workflows/ci.yml). See [tests/README.md](tests/README.md) for Docker and Chromium setup.

| Changed files | Working directory | Checks |
| --- | --- | --- |
| `apps/web-ui/` | `apps/web-ui/` | `pnpm lint`, `pnpm test --run`, `pnpm build` |
| `apps/api/`, `tests/integration/`, `tests/testkit/`, `tests/go.mod`, `tests/go.sum` | `apps/api/` | `go build ./...`, `go vet ./...`, `make test` |
| Same API and test paths as above | Repository root | `make test-integration` |
| Any path above, plus `docker/`, `tests/e2e/`, or the root `Makefile` | Repository root | `make test-e2e` |

- Run all rows for changes to `.github/workflows/ci.yml`. For documentation-only changes, verify links, paths, and commands. Report failed or skipped checks and why.
- Add a regression test for each bug fix when practical. Use unit tests for business logic, integration tests for HTTP contracts, persistence and permissions, and E2E tests for browser workflows, Docker CLI behavior and public proxy routing.
- Assert user-visible behavior in browser tests. Wait for observable conditions instead of fixed sleeps. Isolate fixtures and credentials, and clean up resources created by each test.

## Frontend

- Keep downloaded shadcn components in `apps/web-ui/src/components/ui/` unmodified. Put app-specific wrappers outside that directory and shared style compatibility rules in `src/index.css`. Reuse existing components, design tokens and theme variables.
- Use the existing `bizify` ViewModel pattern for page state and the shared `services/api.ts` client for API requests. Keep browser registry requests in `services/registry.service.ts` and use `/api/registry/*`.
- Localize user-facing text with i18next. Update `en.json`, `zh-CN.json` and `ru.json` in [src/locales](apps/web-ui/src/locales) together. Preserve placeholders, component tags and locale-specific plural forms. Check [i18n.test.ts](apps/web-ui/src/i18n.test.ts) for parity requirements.
- Preserve existing URL-backed filters, sorting and pagination. Test loading, empty, error and access-denied states where relevant.

## Backend and compatibility

- Keep HTTP handlers in `service`, use cases in `biz`, and persistence in `data`. Register routes in their existing public, session or admin group.
- Regenerate code from its sources. In `apps/api/`, run `make ent` after schema changes, `make wire` after dependency wiring changes, or `make api` for both in order. Never hand-edit generated Ent or Wire files.
- For SQLite schema changes, test upgrading a legacy database, verify existing data and backfills, then restart and check that the data remains readable.
- Preserve public API compatibility unless a breaking change is explicitly requested. Keep Go responses, frontend service types, contract tests and the design document in sync. Document migration steps for breaking changes.
- Update the deployment guide and applicable [configuration examples](.env.example) when adding or changing environment variables.

## Registry and authorization

- Keep browser sessions and Docker tokens separate. Both use the shared repository permission model. Administrators bypass patterns. For other roles, no patterns means unrestricted repository scope for that role. Test both allowed and denied requests when changing authorization.
- Preserve [Caddy routing order](docker/rootfs/etc/caddy/Caddyfile). Return 404 for public requests to `/api/internal` and its descendants before the API proxy and SPA fallback. For `PUT /v2/*`, only blob upload completion goes directly to Distribution. Send all other PUTs under that prefix to the API so manifest writes pass through TagGuard. Verify proxy changes through the public port.
- Serve the catalog from `repo_meta`. Preserve freshness through webhooks, reconciliation and post-GC resync. Reuse `internal/util/registryfetch` for upstream registry requests.
- Test catalog changes through both the unrestricted SQL path and the repository-pattern filtering path. Check filtering, ordering, totals and pagination. Exclude unauthorized repositories from counts and results.
- Preserve nested repository names, multi-platform images and non-image OCI artifacts. See the [registry contract tests](tests/integration/registry_contracts_test.go) for examples.

## Scope and commits

Keep changes focused. Avoid unrelated refactoring, formatting churn and dependency upgrades. Use Conventional Commits. The release workflow generates changelog entries from commit messages.
