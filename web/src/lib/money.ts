import { convert, EMPTY_RATES, type RateTable } from "@financially/domain/fx";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect } from "react";
import { toast } from "sonner";

import { authedApi, HTTPError, type Account, type AccountKind } from "./api";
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
  byKind: Partial<Record<AccountKind, number>>;
  /** Accounts whose currency has no rate yet; left out of the totals. */
  unconverted: Account[];
};

/** Net worth in the base currency. Balances are signed, so debts subtract themselves. */
export function netWorth(accounts: Account[], base: string, rates: RateTable): NetWorth {
  const out: NetWorth = { assets: 0, liabilities: 0, total: 0, byKind: {}, unconverted: [] };
  for (const a of accounts) {
    const v = convert(a.balance_minor, a.currency, base, rates);
    if (v === null) {
      out.unconverted.push(a);
      continue;
    }
    if (v < 0) out.liabilities += v;
    else out.assets += v;
    out.byKind[a.kind] = (out.byKind[a.kind] ?? 0) + v;
    out.total += v;
  }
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
