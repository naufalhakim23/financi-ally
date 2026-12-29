import { useSyncExternalStore } from "react";

import type { ImportMapping, TradeImportMapping } from "@/lib/api";

// Preferences, per browser like the theme. They change how numbers are shown
// and typed, and what quick-add starts with, never what is stored.

export type Prefs = {
  coupons: "gross" | "net";
  idxUnit: "shares" | "lots";
  hideBalances: boolean;
  /** Quick-add starts where the last one ended. */
  lastAccountId?: string;
  lastCategory?: { expense?: string; income?: string };
  /** CSV column mapping per account, so the second import is upload and go. */
  importMappings?: Record<string, ImportMapping>;
  tradeImportMappings?: Record<string, TradeImportMapping>;
};

const KEY = "fa_prefs";
// Balances start hidden: this gets opened on shared screens and in public.
const DEFAULTS: Prefs = { coupons: "gross", idxUnit: "shares", hideBalances: true };
const listeners = new Set<() => void>();
let cache: Prefs | null = null;

function read(): Prefs {
  if (cache) return cache;
  try {
    cache = { ...DEFAULTS, ...(JSON.parse(localStorage.getItem(KEY) ?? "{}") as Partial<Prefs>) };
  } catch {
    cache = DEFAULTS;
  }
  return cache;
}

export function setPref<K extends keyof Prefs>(key: K, value: Prefs[K]) {
  cache = { ...read(), [key]: value };
  try {
    localStorage.setItem(KEY, JSON.stringify(cache));
  } catch {
    // A preference, not something to fail on.
  }
  listeners.forEach((l) => l());
}

export function usePrefs(): Prefs {
  return useSyncExternalStore(
    (l) => {
      listeners.add(l);
      return () => listeners.delete(l);
    },
    read,
  );
}

/** IDX trades in lots of 100 shares. */
export const LOT = 100;
