// API client over the shared OpenAPI contract.
//
// Ported from mobile/src/lib/api.ts and deliberately kept close to it: same
// HTTPError shape, same 15s timeout, same single 401 refresh-retry. What differs is the two things that are actually
// platform-specific — there is no SecureStore (the access token lives in a
// module variable, the refresh token in an httpOnly cookie), and every request
// sends credentials so that cookie rides along.
//
// src/lib/api-types.ts is generated from the contract by `yarn gen`; never
// hand-edit it.

import createClient, { type Middleware } from "openapi-fetch";

import type { components, paths } from "./api-types";

type S = components["schemas"];

export type { paths };
export type User = S["User"];
export type AuthResponse = S["AuthResponse"];
export type ApiError = S["Error"];
export type FxRate = S["FxRate"];
export type FxRateList = S["FxRateList"];
export type Account = S["Account"];
export type AccountKind = S["AccountKind"];
export type AccountCreate = S["AccountCreate"];
export type AccountUpdate = S["AccountUpdate"];
export type Category = S["Category"];
export type CategoryCreate = S["CategoryCreate"];
export type Transaction = S["Transaction"];
export type TransactionCreate = S["TransactionCreate"];
export type TransferCreate = S["TransferCreate"];
export type ImportMapping = S["ImportMapping"];
export type ImportPreview = S["ImportPreview"];
export type ImportCommitRow = S["ImportCommitRow"];
export type TradeImportMapping = S["TradeImportMapping"];
export type TradeImportPreview = S["TradeImportPreview"];
export type TradeImportCommit = S["TradeImportCommit"];
export type Exchange = S["Exchange"];
export type Instrument = S["Instrument"];
export type InstrumentCreate = S["InstrumentCreate"];
export type PriceCreate = S["PriceCreate"];
export type Trade = S["Trade"];
export type TradeCreate = S["TradeCreate"];
export type Holding = S["Holding"];
export type NewsItem = S["NewsItem"];
export type Chart = S["Chart"];
export type Fundamentals = S["Fundamentals"];
export type PortfolioHistory = S["PortfolioHistory"];

// Same origin, always: the SPA is served next to the API behind a proxy that
// maps /api → the Go server (vite.config.ts does the same in dev). That is what
// lets the refresh cookie be SameSite=Lax with no CORS and no CSRF token.
const BASE_URL = "/api";

export class HTTPError extends Error {
  status: number;
  body: ApiError | null;
  constructor(status: number, body: ApiError | null) {
    super(body?.message ?? `request failed (${status})`);
    this.status = status;
    this.body = body;
  }
}

// --- access token -----------------------------------------------------------
// In memory only. localStorage would mean one XSS is a permanent account
// takeover; a reload instead re-derives a token from the httpOnly refresh
// cookie, which script cannot read.

let accessToken = "";
let refreshing: Promise<string> | null = null;

export function setAccessToken(token: string): void {
  accessToken = token;
}

export function getAccessToken(): string {
  return accessToken;
}

/**
 * Exchange the refresh cookie for a fresh access token.
 *
 * Concurrent callers share one in-flight request: refresh tokens rotate, so two
 * parallel refreshes would race and one of them would present an already-spent
 * token — which the server correctly treats as replay and rejects, logging the
 * user out mid-session.
 */
export function refreshAccessToken(): Promise<string> {
  if (!refreshing) {
    refreshing = rawRefresh().finally(() => {
      refreshing = null;
    });
  }
  return refreshing;
}

async function rawRefresh(): Promise<string> {
  // Empty body: the token comes from the fa_refresh cookie the browser sends.
  const res = await client.POST("/auth/refresh", { body: {} });
  // Only a 401 means "no valid cookie". Collapsing a 500 into the same empty
  // string would tell the boot path a signed-in user is signed out.
  if (res.error !== undefined || !res.data) {
    accessToken = "";
    if (res.response.status === 401) return "";
    throw new HTTPError(res.response.status, isApiError(res.error) ? res.error : null);
  }
  accessToken = res.data.access_token;
  return accessToken;
}

// --- client -----------------------------------------------------------------

const TIMEOUT_MS = 15_000;

const client = createClient<paths>({
  baseUrl: BASE_URL,
  // The refresh cookie is same-origin, but being explicit keeps the intent
  // legible and survives a future move to a sibling host.
  credentials: "include",
  // `Request.signal` is never null — a Request always carries one — so a
  // `if (req.signal) return fetch(req)` guard would disable the timeout
  // entirely. Compose instead: whichever fires first wins, so a caller's own
  // signal (the health poll) still cancels, and every request still has a
  // ceiling rather than hanging until the browser gives up.
  fetch: (req: Request) =>
    fetch(req, { signal: AbortSignal.any([req.signal, AbortSignal.timeout(TIMEOUT_MS)]) }),
});

// Every authed call carries the bearer.
const authMiddleware: Middleware = {
  onRequest({ request }) {
    if (accessToken) request.headers.set("Authorization", `Bearer ${accessToken}`);
    return request;
  },
};
client.use(authMiddleware);

function isApiError(v: unknown): v is ApiError {
  return !!v && typeof v === "object" && "code" in v && "message" in v;
}

type FetchResult<T> = { data?: T; error?: unknown; response: Response };

// openapi-fetch hands non-2xx back as `{ error }` rather than throwing; the rest
// of the app expects an HTTPError. 204 → void. A non-JSON error body (proxy
// HTML on a 5xx) has no `code`, so it surfaces status-only instead of crashing.
function unwrap<T>(r: FetchResult<T>): T {
  if (r.response.status === 204) return undefined as T;
  if (r.error !== undefined) {
    throw new HTTPError(r.response.status, isApiError(r.error) ? r.error : null);
  }
  return r.data as T;
}

/**
 * Run an authed call, refreshing once on a 401 and retrying.
 *
 * The access token is short-lived by design, so a 401 mid-session is the normal
 * case, not an error worth surfacing. Only a failed refresh is a real logout.
 */
async function authed<T>(call: () => Promise<FetchResult<T>>): Promise<T> {
  const first = await call();
  if (first.response.status !== 401) return unwrap(first);

  const fresh = await refreshAccessToken();
  if (!fresh) return unwrap(first); // refresh failed — surface the original 401
  return unwrap(await call());
}

// --- unauthenticated surface ------------------------------------------------

export const api = {
  health: (signal?: AbortSignal) => client.GET("/healthz", { signal }).then(unwrap),

  register: (email: string, password: string, baseCurrency?: string) =>
    client
      .POST("/auth/register", { body: { email, password, base_currency: baseCurrency } })
      .then(unwrap),

  login: (email: string, password: string) =>
    client.POST("/auth/login", { body: { email, password } }).then(unwrap),

  providers: () => client.GET("/auth/providers").then(unwrap),

  // Answers 204 whether or not the address is registered — the UI must say
  // "if that address has an account…" and never confirm one exists.
  forgotPassword: (email: string) =>
    client.POST("/auth/password/forgot", { body: { email } }).then(unwrap),

  resetPassword: (email: string, code: string, password: string) =>
    client.POST("/auth/password/reset", { body: { email, code, password } }).then(unwrap),
};

// --- authenticated surface --------------------------------------------------

export const authedApi = {
  me: () => authed(() => client.GET("/auth/me")),
  verifyEmail: (code: string) => authed(() => client.POST("/auth/email/verify", { body: { code } })),
  resendVerification: () => authed(() => client.POST("/auth/email/resend")),

  // Empty body: the server revokes the token from the cookie and clears it.
  logout: () => authed(() => client.POST("/auth/logout", { body: {} })),

  listFxRates: () => authed(() => client.GET("/fx/rates")),
  refreshFxRates: () => authed(() => client.POST("/fx/rates/refresh")),

  listAccounts: () => authed(() => client.GET("/accounts")),
  createAccount: (body: AccountCreate) => authed(() => client.POST("/accounts", { body })),
  updateAccount: (id: string, body: AccountUpdate) =>
    authed(() => client.PATCH("/accounts/{id}", { params: { path: { id } }, body })),
  deleteAccount: (id: string) =>
    authed(() => client.DELETE("/accounts/{id}", { params: { path: { id } } })),

  listCategories: () => authed(() => client.GET("/categories")),
  createCategory: (body: CategoryCreate) => authed(() => client.POST("/categories", { body })),
  deleteCategory: (id: string) =>
    authed(() => client.DELETE("/categories/{id}", { params: { path: { id } } })),

  listTransactions: (query: { account_id?: string; limit?: number }) =>
    authed(() => client.GET("/transactions", { params: { query } })),
  createTransaction: (body: TransactionCreate) =>
    authed(() => client.POST("/transactions", { body })),
  deleteTransaction: (id: string) =>
    authed(() => client.DELETE("/transactions/{id}", { params: { path: { id } } })),
  createTransfer: (body: TransferCreate) => authed(() => client.POST("/transfers", { body })),
  previewImport: ({ id, ...body }: { id: string; csv: string; mapping?: ImportMapping }) =>
    authed(() => client.POST("/accounts/{id}/import/preview", { params: { path: { id } }, body })),
  commitImport: ({ id, rows }: { id: string; rows: ImportCommitRow[] }) =>
    authed(() => client.POST("/accounts/{id}/import", { params: { path: { id } }, body: { rows } })),
  scanPicture: ({ id, image }: { id: string; image: string }) =>
    authed(() => client.POST("/accounts/{id}/scan", { params: { path: { id } }, body: { image } })),
  previewTradeImport: ({ id, ...body }: { id: string; csv: string; mapping?: TradeImportMapping }) =>
    authed(() => client.POST("/accounts/{id}/trades/import/preview", { params: { path: { id } }, body })),
  commitTradeImport: ({ id, ...body }: TradeImportCommit & { id: string }) =>
    authed(() => client.POST("/accounts/{id}/trades/import", { params: { path: { id } }, body })),

  listInstruments: () => authed(() => client.GET("/instruments")),
  createInstrument: (body: InstrumentCreate) => authed(() => client.POST("/instruments", { body })),
  setPrice: ({ id, ...body }: PriceCreate & { id: string }) =>
    authed(() => client.POST("/instruments/{id}/prices", { params: { path: { id } }, body })),
  refreshPrices: () => authed(() => client.POST("/prices/refresh")),
  listTrades: (instrumentId?: string) =>
    authed(() => client.GET("/trades", { params: { query: { instrument_id: instrumentId } } })),
  createTrade: (body: TradeCreate) => authed(() => client.POST("/trades", { body })),
  deleteTrade: (id: string) => authed(() => client.DELETE("/trades/{id}", { params: { path: { id } } })),
  listHoldings: () => authed(() => client.GET("/holdings")),
  listNews: (id: string) => authed(() => client.GET("/instruments/{id}/news", { params: { path: { id } } })),
  getChart: (id: string) => authed(() => client.GET("/instruments/{id}/chart", { params: { path: { id } } })),
  getFundamentals: (id: string) => authed(() => client.GET("/instruments/{id}/fundamentals", { params: { path: { id } } })),
  getPortfolioHistory: (currency: string) => authed(() => client.GET("/portfolio/history", { params: { query: { currency } } })),
};
