# Dockery development guidelines

Use the [design document](docs/dockery-design.md) for architecture and API contracts, and the [deployment guide](docs/deployment.md) for runtime configuration.

## Development and checks

- Run `make dev` from the repository root for the full stack on port `5001`. For Go-only work, run `make run` from `apps/api/` instead. Both bind port `5001`. Set `DOCKERY_ADMIN_PASSWORD` when initializing a fresh Go-only database.
- In `apps/web-ui/`, use the pnpm version pinned in `package.json`. Run `pnpm install --frozen-lockfile` and `pnpm dev` for hot reload. Vite serves port `5173` and proxies `/api`, `/token`, and `/v2` to port `5001`.
- Verify frontend changes with `pnpm lint`, `pnpm test --run`, and `pnpm build` from `apps/web-ui/`. Verify backend changes with `go test ./...` from `apps/api/`.
- Run `make test-integration` and `make test-e2e` from the root for cross-component regressions. See [tests/README.md](tests/README.md) for setup.
- Regenerate ent with `make ent` after schema changes and Wire with `make wire` after dependency wiring changes. Run both from `apps/api/`.

## Frontend

- Keep downloaded shadcn components in `apps/web-ui/src/components/ui/` unmodified. Put app-specific wrappers outside that directory and shared style compatibility rules in `src/index.css`.
- Use the existing `bizify` ViewModel pattern for page state and the shared `services/api.ts` client for API requests. Keep browser registry requests in `services/registry.service.ts` and use `/api/registry/*`.

## Backend

- Keep HTTP handlers in `service`, use cases in `biz`, and persistence in `data`. Register routes in their existing public, session, or admin group. Keep `/api/internal/*` private and route manifest PUTs through TagGuard.
- Keep browser sessions and Docker tokens separate. Both use the shared repository permission model. Administrators bypass patterns. For other roles, no patterns means unrestricted repository scope for that role.
- Serve the catalog from `repo_meta`. Preserve freshness through webhooks, reconciliation, and post-GC resync. Reuse `internal/util/registryfetch` for upstream registry requests.

## Commits

Use Conventional Commits. The release workflow generates changelog entries from commit messages.
