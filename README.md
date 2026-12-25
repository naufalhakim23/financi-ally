# FinanciAlly v2

Net worth and portfolio tracker: cash in many currencies, IDX and US stocks, SBN
bonds and crypto, with news for what you hold. Multi-user, every row scoped to
one user. Go (chi + oapi-codegen + pgx) backend + Vite React web client with the
Orca look. v1 (double-entry ledger, offline mobile, shared books) is recoverable from `0bb8b41`.

> Plan: `agent-memory/plans/financi-ally/v2.md`. Decision log: `docs/decision_logs/0017-v2-reset.md`.
> Status: **V4 news**: accounts, transactions and transfers, plus IDX/US stocks
> (Yahoo), crypto (CoinGecko), manual instruments and SBN bonds with trades, positions
> and P&L, and Google News headlines per stock. Deploy (V5) is next.

## Repo map

```
financi-ally/
├─ docker/compose.yml     local Postgres (project financially-v2, host port 5434)
├─ shared-context/
│  ├─ contracts/openapi.yaml   source of truth → BE + web codegen
│  └─ domain/             pure money + fx + validation helpers (Vitest)
├─ backend/               Go service
│  ├─ cmd/server/         entrypoint
│  ├─ api/                generated.go (regen from the contract)
│  └─ internal/           auth · config · db · fx · handler · mail · pkg/{ctxkey,money}
└─ web/                   Vite + React SPA (TanStack Query, Tailwind v4, shadcn components)
```

## Prerequisites

- Go 1.26+
- Node 20+ (tested on 25) + npm
- Docker (for local Postgres)
- `oapi-codegen` + `air`: `cd backend && make install-tools`

## Quick start

```bash
# 1. Postgres
docker compose -f docker/compose.yml up -d

# 2. Backend
cd backend
cp .env.example .env
make install-tools   # one-time: oapi-codegen + air
make gen             # generate API from ../shared-context/contracts/openapi.yaml
make run             # http://localhost:8080/healthz

# 3. Web
cd ../web
yarn install
yarn gen             # generate src/lib/api-types.ts from the shared contract
yarn dev             # http://localhost:5173, proxies /api to :8080
```

## Web client

Online-only browser client. No WatermelonDB, no service worker, no offline mode:
TanStack Query is the only cache, and a mutation invalidates what it touched.
Desktop-first responsive layout (sidebar + fluid content), not a phone shape in a
browser.

**Auth is same-origin by design.** The access token lives in memory only; the
refresh token lives in an `httpOnly` `fa_refresh` cookie, so one XSS is not a
permanent account takeover on a finance app. That requires the SPA and the API to
share an origin, which is why dev proxies `/api` through Vite instead of pointing
at `:8080` directly, and why prod runs behind Caddy. Same-origin is also what
removes the need for CORS and a CSRF token.

Enable it on the backend (mobile's body-based refresh flow is unaffected):

```bash
WEB_COOKIE_AUTH=true
WEB_COOKIE_SECURE=false   # true in production; a Secure cookie is not stored over http://
WEB_COOKIE_PATH=/api/auth # what the BROWSER sees, not what Go listens on
```

`WEB_COOKIE_PATH` fails quietly when wrong: login works, then a reload signs the
user out.

### Serving it (production shape)

```bash
docker compose -f docker/compose.yml --profile web up --build   # http://localhost:8081
```

Caddy serves the built SPA and proxies `/api/*` to the Go server, stripping the
prefix. `API_UPSTREAM` defaults to `host.docker.internal:8080` because the
backend still runs on the host; point it at `backend:8080` once the backend is a
compose service.

### Web scripts

| command | does |
|---|---|
| `yarn dev` | dev server on :5173 with the `/api` proxy |
| `yarn build` | typecheck + production build to `dist/` |
| `yarn check` | `tsc -b` only (note: `yarn run check`, `yarn check` is yarn's own builtin) |
| `yarn gen` | regenerate `src/lib/api-types.ts` from the contract |

## Tests

Backend integration tests hit a real Postgres; set `DATABASE_URL` or they skip.

```bash
cd backend
DATABASE_URL="postgres://financially:financially@localhost:5434/financially?sslmode=disable" make test
# Run serialized if packages share the DB (each truncates all tables):
DATABASE_URL=... go test -p 1 ./internal/...
```

## Make targets (backend)

| target | does |
|---|---|
| `make gen` | regenerate `api/generated.go` from the shared contract |
| `make build` | build server binary |
| `make run` | build + run |
| `make dev` | hot-reload via `air` |
| `make test` | `go test ./...` |
| `make install-tools` | install oapi-codegen + air |

## Contract / codegen

The single OpenAPI source of truth lives at `shared-context/contracts/openapi.yaml`.
From the repo root, one command regenerates both clients:

| target | does |
|---|---|
| `make generate-contract` | regen backend + web bindings |
| `make gen-backend` | regen backend only |
| `make gen-web` | regen web only |
| `make test-domain` | run the shared money-logic suite (Vitest) |

Backend uses [oapi-codegen](https://github.com/oapi-codegen/oapi-codegen) (strict-server + chi);
web uses [openapi-typescript](https://github.com/openapi-ts/openapi-typescript) (types) +
[openapi-fetch](https://openapi-ts.github.io/openapi-fetch/) (typed client). Edit the contract
once, run `make generate-contract`, both sides update.

## Roadmap (v2)

- **V0** ✅ scaffold: v1 ledger/sync/books/budgets/recurring/mobile removed, fresh baseline migration, Orca shell
- **V1** ✅ money: accounts, categories, signed transactions, transfers, net worth (cash + FX)
- **V2** ✅ holdings: instruments, trades, positions, Yahoo + CoinGecko + manual prices
- **V3** ✅ SBN: bonds valued at face value (or a price you set), coupon schedule, coupons auto-posted as income (net of 10% tax); Settings: gross/net coupons, IDX shares/lots
- **V4** ✅ news: CNBC Indonesia + Kontan feeds (summary, image, direct link, collected hourly) and Google News per stock (fetched when opened, every 3h at most); 30 days kept
- **V5** deploy: open signup, email verification, rate limits, nightly backups

v1's milestones (M0–M10) are recorded in `docs/decision_logs/0001`–`0016` on `main`.
