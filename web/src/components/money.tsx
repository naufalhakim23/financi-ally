import { format, scale } from "@financially/domain/money";

import { usePrefs } from "@/lib/prefs";
import { cn } from "@/lib/utils";

// Money on screen.
//
// One format everywhere: the viewer's locale places the ISO code and picks the
// separators (en: "IDR 1,240,000", id: "IDR 1.240.000", de: "1.240.000 IDR"),
// and the currency's own scale picks the decimals (IDR 0, USD 2, KWD 3). An
// ISO code rather than a symbol because $ is USD, SGD and AUD at once and this
// app shows several currencies side by side. Exact amounts go into Intl as
// decimal strings, so they never pass through a float.

/** What a hidden balance shows. */
export const MASK = "•••••";

const cache = new Map<string, Intl.NumberFormat>();
function nf(currency: string, compact: boolean): Intl.NumberFormat | null {
  const key = `${currency}:${compact}`;
  let f = cache.get(key);
  if (!f) {
    try {
      const sc = scale(currency);
      f = new Intl.NumberFormat(undefined, {
        style: "currency",
        currency,
        currencyDisplay: "code",
        ...(compact ? { notation: "compact", maximumFractionDigits: 1 } : { minimumFractionDigits: sc, maximumFractionDigits: sc }),
      });
    } catch {
      return null; // not an ISO code; callers fall back to the bare figure
    }
    cache.set(key, f);
  }
  return f;
}

type Part = { type: string; value: string };

/** Locale-ordered parts of an amount, the sign left to the caller. */
function parts(currency: string, value: number | `${number}`, compact = false): Part[] {
  const f = nf(currency, compact);
  if (!f) return [{ type: "integer", value: String(value) }, { type: "literal", value: " " }, { type: "currency", value: currency }];
  return f.formatToParts(value as number).filter((p) => p.type !== "minusSign");
}

const join = (ps: Part[], hidden: boolean) => (hidden ? maskJoin(ps) : ps.map((p) => p.value).join(""));

// Keep the code and its spacing where the locale put it; one mask for the figure.
function maskJoin(ps: Part[]): string {
  let out = "";
  let masked = false;
  for (const p of ps) {
    if (p.type === "currency" || p.type === "literal") out += p.value;
    else if (!masked) {
      out += MASK;
      masked = true;
    }
  }
  return out;
}

/** "IDR 1,240,000" from minor units. */
export function formatMoney(currency: string, minor: number, hidden = false): string {
  const sign = minor < 0 && !hidden ? "−" : "";
  return sign + join(parts(currency, format(currency, Math.abs(minor)) as `${number}`), hidden);
}

/** A float amount (charts, projections): exact enough to read, never to store. */
export function formatValue(currency: string, value: number, { hidden = false, compact = false, signed = false } = {}): string {
  const sign = hidden ? "" : value < 0 ? "−" : signed && value > 0 ? "+" : "";
  return sign + join(parts(currency, Math.abs(value), compact), hidden);
}

export function useHidden(): boolean {
  return usePrefs().hideBalances;
}

export type AmountSize = "hero" | "lg" | "base" | "sm";

const SIZE: Record<AmountSize, string> = {
  hero: "text-amount-hero font-bold",
  lg: "text-amount-lg font-bold",
  base: "text-amount font-medium",
  sm: "text-amount-sm font-medium",
};

/**
 * A signed figure, masked while balances are hidden.
 *
 * `tone="flow"` colors by sign — green for money in, plain ink for money out.
 * Red is reserved for errors and destructive actions, never for ordinary
 * spending: a grocery run is not a failure, and coloring it red trains the user
 * to ignore the one color that should stop them. Market losses are the
 * exception (see holdings), because every broker colors them red.
 */
export function Amount({
  currency,
  minor,
  size = "base",
  tone = "plain",
  showSign = false,
  className,
}: {
  currency: string;
  minor: number | null;
  size?: AmountSize;
  tone?: "plain" | "flow" | "dim";
  showSign?: boolean;
  className?: string;
}) {
  const hidden = useHidden();
  // Null means "we could not convert this", never zero. Showing 0 where a
  // number is unknown is the one rounding error a user cannot detect.
  if (minor === null) {
    return <span className={cn("text-faint text-amount-sm font-mono", className)}>—</span>;
  }

  const positive = minor > 0;
  const sign = hidden ? "" : showSign && minor !== 0 ? (positive ? "+" : "−") : minor < 0 ? "−" : "";
  const ps = parts(currency, format(currency, Math.abs(minor)) as `${number}`);
  let masked = false;

  return (
    <span
      className={cn(
        "tabular font-mono whitespace-nowrap",
        SIZE[size],
        !hidden && tone === "flow" && positive && "text-success-strong",
        tone === "flow" && (hidden || !positive) && "text-ink",
        tone === "dim" && "text-dim",
        className,
      )}
    >
      {sign}
      {ps.map((p, i) => {
        if (p.type === "currency") return <span key={i} className="text-faint text-mono-meta">{p.value}</span>;
        if (p.type === "literal") return <span key={i}>{p.value}</span>;
        if (!hidden) return p.value;
        if (masked) return null;
        masked = true;
        return (
          <span key={i} aria-label="hidden">
            {MASK}
          </span>
        );
      })}
    </span>
  );
}

/** Currencies with no minor unit take no decimals in an input, either. */
export function decimalsFor(currency: string): number {
  return scale(currency);
}
