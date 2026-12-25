import { QueryClient } from "@tanstack/react-query";

import { HTTPError } from "./api";

/**
 * The only cache in this client. There is no local database and no sync
 * protocol — a mutation invalidates what it touched and the server answers
 * again, which is what `useObservable(query.observe())` becomes on the web.
 */
export const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      // Money changes when the user changes it, not on a timer. A short stale
      // window keeps tab-switching cheap without ever showing a figure the
      // server has already contradicted.
      staleTime: 30_000,
      refetchOnWindowFocus: true,
      retry: (failureCount, error) => {
        // 4xx means the request was wrong, not unlucky — retrying a 403 just
        // delays the error the user needs to see. Retry the rest twice.
        if (error instanceof HTTPError && error.status < 500) return false;
        return failureCount < 2;
      },
    },
    mutations: {
      // Never automatically. A retried POST /entries could double-post money.
      retry: false,
    },
  },
});

/**
 * Query keys. Everything money-related sits under "money" so one mutation can
 * invalidate balances, lists and net worth together: a balance computed from
 * a stale transaction list is the wrong number with no visible symptom.
 */
export const qk = {
  money: ["money"] as const,
  accounts: ["money", "accounts"] as const,
  transactions: (accountId?: string) => ["money", "transactions", accountId ?? "all"] as const,
  categories: ["money", "categories"] as const,
  fxRates: ["money", "fx"] as const,
  instruments: ["money", "instruments"] as const,
  holdings: ["money", "holdings"] as const,
  trades: (instrumentId?: string) => ["money", "trades", instrumentId ?? "all"] as const,
  news: (instrumentId: string) => ["news", instrumentId] as const,
  chart: (instrumentId: string) => ["chart", instrumentId] as const,
  fundamentals: (instrumentId: string) => ["fundamentals", instrumentId] as const,
  // Under "money" so a new trade refetches it with everything else.
  portfolioHistory: (currency: string) => ["money", "portfolio-history", currency] as const,
};
