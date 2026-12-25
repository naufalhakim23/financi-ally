import { convert, EMPTY_RATES, type RateTable } from "@financially/domain/fx";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect } from "react";
import { toast } from "sonner";

import { authedApi, HTTPError, type Account, type AccountKind, type Exchange, type Holding } from "./api";
import { qk } from "./query";

export const KIND_LABEL: Record<AccountKind, string> = {
  cash: "Cash",
  bank: "Bank",
  ewallet: "E-wallet",
  credit_card: "Credit card",
  loan: "Loan",
  brokerage: "Brokerage cash",
  crypto_wallet: "Crypto wallet",
  other: "Other",
};
export const KINDS = Object.keys(KIND_LABEL) as AccountKind[];

export const EXCHANGE_LABEL: Record<Exchange, string> = {
  IDX: "IDX stock",
  US: "US stock",
  CRYPTO: "Crypto",
  MANUAL: "Manual (price it yourself)",
  SBN: "SBN (ORI, SBR, ST, FR)",
};

/** MANUAL and SBN instruments are the user's own; only they can price them. */
export const ownPriced = (e: Exchange) => e === "MANUAL" || e === "SBN";

/** Overview's allocation buckets: account kinds plus everything held. */
export type Bucket = AccountKind | "holdings";
export const BUCKET_LABEL: Record<Bucket, string> = { ...KIND_LABEL, holdings: "Investments" };
export const isLiability = (k: AccountKind) => k === "credit_card" || k === "loan";

/** Local calendar date as YYYY-MM-DD; toISOString would give UTC's date. */
export function today(): string {
  const d = new Date();
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}

export function errorMessage(e: unknown): string {
  return e instanceof HTTPError ? e.message : "Something went wrong";
}

export const useAccounts = () =>
  useQuery({ queryKey: qk.accounts, queryFn: () => authedApi.listAccounts().then((r) => r.accounts) });

export const useCategories = () =>
  useQuery({ queryKey: qk.categories, queryFn: () => authedApi.listCategories().then((r) => r.categories) });

export const useTransactions = (accountId?: string, limit?: number) =>
  useQuery({
    queryKey: [...qk.transactions(accountId), limit ?? 100],
    queryFn: () => authedApi.listTransactions({ account_id: accountId, limit }).then((r) => r.transactions),
  });

export const useInstruments = () =>
  useQuery({ queryKey: qk.instruments, queryFn: () => authedApi.listInstruments().then((r) => r.instruments) });

export const useHoldings = () =>
  useQuery({ queryKey: qk.holdings, queryFn: () => authedApi.listHoldings().then((r) => r.holdings) });

export const useTrades = (instrumentId?: string) =>
  useQuery({ queryKey: qk.trades(instrumentId), queryFn: () => authedApi.listTrades(instrumentId).then((r) => r.trades) });

/** Headlines for a stock. The server refetches at most every few hours, so a long staleTime is fine. */
export const useNews = (instrumentId: string, enabled: boolean) =>
  useQuery({
    queryKey: qk.news(instrumentId),
    queryFn: () => authedApi.listNews(instrumentId),
    enabled,
    staleTime: 30 * 60_000,
  });

// Price history and fundamentals change daily at most; the server caches them too.
export const useChart = (instrumentId: string) =>
  useQuery({ queryKey: qk.chart(instrumentId), queryFn: () => authedApi.getChart(instrumentId), staleTime: 60 * 60_000 });

export const useFundamentals = (instrumentId: string, enabled: boolean) =>
  useQuery({
    queryKey: qk.fundamentals(instrumentId),
    queryFn: () => authedApi.getFundamentals(instrumentId),
    enabled,
    staleTime: 6 * 60 * 60_000,
  });

export const usePortfolioHistory = (currency: string) =>
  useQuery({ queryKey: qk.portfolioHistory(currency), queryFn: () => authedApi.getPortfolioHistory(currency), staleTime: 60 * 60_000 });

/** What a holding is worth in its own currency. Unpriced: at cost. */
export const holdingValue = (h: Holding) => h.value_minor ?? h.cost_minor;

export function useRates() {
  return useQuery({
    queryKey: qk.fxRates,
    queryFn: (): Promise<RateTable> =>
      authedApi.listFxRates().then((r) => (r.rates.length ? { rates: r.rates, asOf: r.as_of } : EMPTY_RATES)),
  });
}

/** A mutation that refreshes every money query after it lands. */
export function useMoneyMutation<A, R>(fn: (a: A) => Promise<R>, opts?: { onSuccess?: (r: R) => void }) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSuccess: (r) => {
      void qc.invalidateQueries({ queryKey: qk.money });
      opts?.onSuccess?.(r);
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
}

export type NetWorth = {
  assets: number;
  liabilities: number; // <= 0
  total: number;
  byKind: Partial<Record<Bucket, number>>;
  /** Accounts and holdings whose currency has no rate yet; left out of the totals. */
  unconverted: { name: string; currency: string }[];
};

/**
 * Net worth in the base currency: account balances plus holdings at their
 * latest price. Balances are signed, so debts subtract themselves.
 *
 * ponytail: computed in the browser from data it already has. Move it to the
 * server when something other than this screen needs the number (history,
 * export), since float display rounding is fine here but not there.
 */
export function netWorth(accounts: Account[], holdings: Holding[], base: string, rates: RateTable): NetWorth {
  const out: NetWorth = { assets: 0, liabilities: 0, total: 0, byKind: {}, unconverted: [] };
  const add = (bucket: Bucket, name: string, currency: string, minor: number) => {
    const v = convert(minor, currency, base, rates);
    if (v === null) {
      out.unconverted.push({ name, currency });
      return;
    }
    if (v < 0) out.liabilities += v;
    else out.assets += v;
    out.byKind[bucket] = (out.byKind[bucket] ?? 0) + v;
    out.total += v;
  };
  for (const a of accounts) add(a.kind, a.name, a.currency, a.balance_minor);
  for (const h of holdings) add("holdings", h.instrument.symbol, h.instrument.currency, holdingValue(h));
  return out;
}

/** `N` opens quick-add, unless the user is typing somewhere. */
export function useNewShortcut(open: () => void) {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const el = e.target as HTMLElement;
      if (e.key !== "n" || e.metaKey || e.ctrlKey || e.altKey) return;
      if (el.closest("input, textarea, select, [contenteditable], [role=dialog]")) return;
      e.preventDefault();
      open();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open]);
}
