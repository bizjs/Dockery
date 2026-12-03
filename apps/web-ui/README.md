# Dockery — Web UI

React 19 + TypeScript SPA for [Dockery](../../). Browses and manages images served by `dockery-api`; **never talks to `/v2/` directly** — all registry calls go through `/api/registry/*` on the backend (which handles session auth, per-user filtering, and JWT minting for the upstream registry).

## Tech stack

- React 19
- TypeScript
- Vite 8 (Rolldown) + Tailwind v4 via `@tailwindcss/vite`
- shadcn/ui components (`components/ui/`, add via `pnpm ui`)
- React Router v7 (`createBrowserRouter`)
- Vitest (jsdom)
- ViewModels provided by `bizify`

## Scripts

Use Node.js 26 and the pnpm version pinned in `package.json`.

```bash
pnpm install
pnpm dev              # :5173; proxies /api, /token, and /v2 to :5001
pnpm build            # tsc -b && vite build
pnpm lint
pnpm test
pnpm test:coverage
pnpm ui               # shadcn CLI (add/refresh components)
```

## Layout

```
src/
├── main.tsx           entry
├── router.tsx         login and lazy-loaded authenticated routes
├── pages/
│   ├── Login/         username + password → session cookie
│   ├── Catalog/       repo list (filtered server-side by user permissions)
│   ├── TagList/       tags + tag detail drawer
│   └── Admin/Users/   admin-only user CRUD
├── layouts/main/      header (UserMenu) + content + footer
├── components/
│   ├── common/        AuthGuard, ErrorPage, SearchBar, …
│   └── ui/            shadcn/ui generated components
├── services/
│   ├── api.ts           fetch wrapper; unwraps kratoscarf envelope, throws ApiError
│   ├── auth.service.ts  /api/auth/{login,logout,me}
│   ├── user.service.ts  /api/users/*
│   └── registry.service.ts  /api/registry/*  (ONE entry point for image data)
├── hooks/
│   └── use-current-user.ts  singleton CurrentUserViewModel
└── lib/               shared theme, error, and utility code
```

## Authentication flow

1. `AuthGuard` calls `CurrentUserViewModel.bootstrap()`, which loads `GET /api/auth/me`. A 401 redirects to `/login`.
2. `/login` submits to `/api/auth/login`; dockery-api sets the HttpOnly `dockery_session` cookie.
3. Subsequent `fetch`s carry the cookie; `ApiError` with `status === 401` re-triggers the redirect.
4. Logout calls `/api/auth/logout`, clears the in-memory session, then navigates to `/login`.

`AuthGuard` accepts `adminOnly` to gate the admin routes.

## Configuration

Registry requests use same-origin `/api/registry/*` URLs. The Vite development server forwards `/api` to `http://localhost:5001`. Set `APP_VERSION` at build time to control the version displayed in the footer. Local builds default to `dev`.

The all-in-one Dockery image builds and serves the UI. See the [deployment guide](../../docs/deployment.md).

## Adding a language

1. Add a JSON catalog in `src/locales/` using `en.json` as the template. Keep the translation keys, interpolation variables, and markup placeholders. Add extra plural forms required by the language.
2. Import the catalog in `src/i18n.ts` and add it to `locales` with its BCP 47 code and its name in that language. Both language menus and browser language matching use this list.

## Notes for contributors

- **Adding a page**: create `pages/YourPage/{index.tsx,view-model.ts}`, extend `ViewModelBase` from `bizify`, and add the route in `router.tsx`.
- **Registry calls**: always add methods to `services/registry.service.ts`; never call `fetch('/v2/…')` directly — the backend will refuse.
- **Role gating**: read from `currentUserViewModel.state.user.role`; don't trust UI-only checks — the server re-enforces everything.
