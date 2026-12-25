import { convert } from "@financially/domain/fx";
import { couponSchedule } from "@financially/domain/sbn";
import { ChevronDown, ChevronUp, ExternalLink, Plus, RefreshCw, Trash2 } from "lucide-react";
import { useState, useSyncExternalStore } from "react";
import { useSearchParams } from "react-router";

import { PriceChart, RangePicker, type Range } from "@/components/charts";
import { Amount, MASK, useHidden } from "@/components/money";
import { TradeDialog } from "@/components/money-forms";
import { Empty, Page } from "@/components/page";
import { ErrorState, LoadingRows } from "@/components/states";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Sheet, SheetContent, SheetTitle } from "@/components/ui/sheet";
import { authedApi, type Holding } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import {
  errorMessage,
  holdingValue,
  ownPriced,
  today,
  useAccounts,
  useHoldings,
  useMoneyMutation,
  useNewShortcut,
  useRates,
  useChart,
  useFundamentals,
  useNews,
  useTrades,
} from "@/lib/money";
import { LOT, usePrefs } from "@/lib/prefs";
import { cn } from "@/lib/utils";

const num = (s: string) => Number(s).toLocaleString(undefined, { maximumFractionDigits: 8 });
/** Prices to the precision people quote them: 2 decimals for 240.13, more only for sub-unit prices. */
const px = (s: string) => {
  const n = Number(s);
  return n.toLocaleString(undefined, { maximumFractionDigits: Math.abs(n) >= 100 ? 2 : Math.abs(n) >= 1 ? 4 : 8 });
};
const SOURCE: Record<Holding["instrument"]["exchange"], string> = {
  IDX: "Yahoo",
  US: "Yahoo",
  CRYPTO: "CoinGecko",
  SBN: "your price",
  MANUAL: "your price",
};
const signedPct = (r: number) => `${r >= 0 ? "+" : "−"}${Math.abs(r * 100).toFixed(1)}%`;
/** Day change from the previous stored close. */
const dayChange = (h: Holding) => (h.price && h.prev_price && Number(h.prev_price) > 0 ? Number(h.price) / Number(h.prev_price) - 1 : null);
/** IDX quantities in lots when the user picked that in Settings; prices stay per share. */
const qtyText = (h: Holding, qty: string, unit: "shares" | "lots") =>
  unit === "lots" && h.instrument.exchange === "IDX" ? `${num(String(Number(qty) / LOT))} lot` : num(qty);
const dateFmt = new Intl.DateTimeFormat(undefined, { day: "numeric", month: "short" });

function pnl(h: Holding): number | null {
  return h.value_minor !== undefined && h.cost_minor > 0 ? (h.value_minor - h.cost_minor) / h.cost_minor : null;
}

// Mirrors CouponTaxPct in backend/internal/holdings/coupons.go.
const COUPON_TAX = 0.1;
const FREQ = { 1: "yearly", 2: "twice a year", 4: "quarterly", 12: "monthly" } as const;

/** Bond terms and the next coupons on the face value held, gross or net of the 10% final tax per Settings. */
function Coupons({ h }: { h: Holding }) {
  const net = usePrefs().coupons === "net";
  const { coupon_rate: rate, maturity, coupon_freq: freq } = h.instrument;
  if (!rate || !maturity || !freq) return null;
  const face = Math.round(Number(h.qty));
  const coupons = couponSchedule(maturity, freq, Number(rate), face, today(), 6);
  return (
    <div className="border-outline space-y-2 border-b px-3 py-2">
      <p className="text-caption text-dim">
        {rate}% a year, paid {FREQ[freq]}, matures {maturity}. Valued at face value unless you set a price. Each coupon
        is recorded as income (net of 10% tax) in the account you bought through, on its payment date.
      </p>
      {coupons.length === 0 ? (
        <p className="text-caption text-warning-strong">Matured. Record a sell at 1 when the principal arrives.</p>
      ) : (
        <>
          <p className="text-caption text-faint">Next coupons ({net ? "after 10% tax" : "before tax"})</p>
          <ul className="space-y-1">
            {coupons.map((c) => (
              <li key={c.date} className="flex justify-between">
                <span className="text-caption text-dim font-mono">{c.date}</span>
                <Amount currency="IDR" minor={net ? c.amountMinor - Math.round(c.amountMinor * COUPON_TAX) : c.amountMinor} size="sm" />
              </li>
            ))}
          </ul>
        </>
      )}
    </div>
  );
}

const ago = new Intl.RelativeTimeFormat(undefined, { numeric: "auto" });
function since(iso: string): string {
  const h = Math.round((Date.parse(iso) - Date.now()) / 3_600_000);
  return Math.abs(h) < 24 ? ago.format(h, "hour") : ago.format(Math.round(h / 24), "day");
}

/** Headlines naming this stock, from Google News. Stocks only: crypto, SBN and manual have none. */
function News({ h }: { h: Holding }) {
  const stock = h.instrument.exchange === "IDX" || h.instrument.exchange === "US";
  const news = useNews(h.instrument.id, stock);
  const [all, setAll] = useState(false);
  if (!stock) return null;
  return (
    <div className="border-outline border-t">
      <h3 className="text-caption text-faint px-3 pt-3 pb-1">News</h3>
      {news.isPending ? (
        <LoadingRows rows={3} className="p-3" />
      ) : news.isError ? (
        <ErrorState message={errorMessage(news.error)} onRetry={() => void news.refetch()} className="m-3" />
      ) : (
        <>
          {news.data.fresh ? null : (
            <p role="status" className="text-caption text-warning-strong px-3 pb-1">
              Couldn't reach Google News. Showing saved headlines.
            </p>
          )}
          {news.data.items.length === 0 ? (
            <p className="text-caption text-dim px-3 pb-3">No headlines naming {h.instrument.symbol} in the last 30 days.</p>
          ) : (
            <ul className="pb-2">
              {(all ? news.data.items : news.data.items.slice(0, 5)).map((n) => (
                // Native disclosure: click a headline to preview it, then open the original.
                <li key={n.url}>
                  <details className="group/news">
                    <summary className="hover:bg-surface-container focus-visible:ring-focus-ring block cursor-pointer list-none px-3 py-1.5 focus-visible:ring-2 focus-visible:outline-none [&::-webkit-details-marker]:hidden">
                      <span className="text-body text-ink line-clamp-2 group-open/news:line-clamp-none">{n.title}</span>
                      <span className="text-caption text-faint">
                        {n.source} · {since(n.published_at)}
                      </span>
                    </summary>
                    <div className="space-y-2 px-3 pt-1 pb-3">
                      {n.image_url ? (
                        <img src={n.image_url} alt="" loading="lazy" referrerPolicy="no-referrer" className="h-36 w-full rounded-md object-cover" />
                      ) : null}
                      <p className="text-body text-dim">{n.summary || "No summary from this source. Open the article to read it."}</p>
                      <Button asChild size="sm" variant="outline">
                        <a href={n.url} target="_blank" rel="noreferrer noopener">
                          Read on {n.source || "the source"} <ExternalLink />
                        </a>
                      </Button>
                    </div>
                  </details>
                </li>
              ))}
              {!all && news.data.items.length > 5 ? (
                <li className="px-3 pt-1">
                  <Button size="sm" variant="ghost" onClick={() => setAll(true)}>
                    {news.data.items.length - 5} more headlines
                  </Button>
                </li>
              ) : null}
            </ul>
          )}
        </>
      )}
    </div>
  );
}

/** Price history with the user's trades on it. Crypto gets a year of closes; SBN and manual get their stored prices. */
function PriceSection({ h }: { h: Holding }) {
  const chart = useChart(h.instrument.id);
  const trades = useTrades(h.instrument.id);
  const [range, setRange] = useState<Range>("Since buy");
  const n = chart.data?.candles.length ?? 0;
  return (
    <section aria-label={`${h.instrument.symbol} price chart`} className="border-outline border-t">
      <header className="flex items-center justify-between px-3 py-2">
        <h3 className="text-label text-ink font-semibold">
          {h.instrument.symbol} <span className="text-caption text-faint font-normal">{chart.data && !chart.data.ohlc ? "close" : "daily"}</span>
        </h3>
        <RangePicker value={range} onChange={setRange} full="Since buy" />
      </header>
      {chart.isPending || trades.isPending ? (
        <LoadingRows rows={4} className="p-3" />
      ) : chart.isError ? (
        <ErrorState message={errorMessage(chart.error)} onRetry={() => void chart.refetch()} className="m-3" />
      ) : n < 2 ? (
        <p className="text-caption text-dim px-3 pb-3">Not enough price history to chart yet.</p>
      ) : (
        <PriceChart chart={chart.data} trades={trades.data ?? []} avgCost={Number(h.avg_cost) || null} range={range} />
      )}
    </section>
  );
}

const pct = (x?: number) => (x === undefined ? "—" : `${(x * 100).toFixed(1)}%`);
const big = (x?: number) => (x === undefined ? "—" : Intl.NumberFormat(undefined, { notation: "compact", maximumFractionDigits: 2 }).format(x));
const fix = (x?: number) => (x === undefined ? "—" : x.toLocaleString(undefined, { maximumFractionDigits: 2 }));

/** Valuation and analyst figures from Yahoo. Stocks only. */
function FundamentalsCard({ h }: { h: Holding }) {
  const stock = h.instrument.exchange === "IDX" || h.instrument.exchange === "US";
  const f = useFundamentals(h.instrument.id, stock);
  if (!stock) return null;
  if (f.isPending) return <LoadingRows rows={2} className="border-outline border-b p-3" />;
  if (f.isError || !f.data.available)
    return <p className="text-caption text-faint border-outline border-b px-3 py-2">Fundamentals unavailable right now.</p>;
  const d = f.data;
  const price = h.price ? Number(h.price) : undefined;
  const upside = d.target_mean && price ? d.target_mean / price - 1 : undefined;
  const rows: [string, string][] = [
    ["P/E", fix(d.pe)],
    ["P/B", fix(d.pb)],
    ["ROE", pct(d.roe)],
    ["Net margin", pct(d.net_margin)],
    ["Dividend yield", pct(d.dividend_yield)],
    ["EPS", fix(d.eps)],
    ["Revenue", big(d.revenue)],
    ["Market cap", big(d.market_cap)],
  ];
  return (
    <section aria-label="Fundamentals" className="border-outline border-b px-3 py-2">
      <dl className="grid grid-cols-2 gap-x-4 gap-y-1">
        {rows.map(([k, v]) => (
          <div key={k} className="flex justify-between gap-2">
            <dt className="text-caption text-faint">{k}</dt>
            <dd className="text-caption text-ink font-mono">{v}</dd>
          </div>
        ))}
      </dl>
      {d.target_mean ? (
        <p className="text-caption text-dim mt-2">
          Analysts' target {fix(d.target_mean)}
          {d.target_low && d.target_high ? ` (${fix(d.target_low)}–${fix(d.target_high)})` : ""}
          {upside === undefined ? "" : `, ${upside >= 0 ? "+" : ""}${(upside * 100).toFixed(1)}% from today`}
          {d.analysts ? ` · ${d.analysts} analysts` : ""}
          {d.recommendation ? ` · ${d.recommendation.replace("_", " ")}` : ""}
        </p>
      ) : null}
      <p className="text-caption text-faint mt-1">Yahoo Finance, {d.currency ?? h.instrument.currency}. Not advice.</p>
    </section>
  );
}

/** The selected holding's terms, trades and news, plus a price form for instruments the user prices. */
function Detail({ h }: { h: Holding }) {
  const trades = useTrades(h.instrument.id);
  const unit = usePrefs().idxUnit;
  const accounts = useAccounts().data ?? [];
  const del = useMoneyMutation(authedApi.deleteTrade);
  const [close, setClose] = useState("");
  const setPrice = useMoneyMutation(authedApi.setPrice, { onSuccess: () => setClose("") });

  return (
    <section className="min-w-0">
      <header className="border-outline border-b px-3 py-2">
        <h2 className="text-body-lg text-ink font-semibold">
          {h.instrument.symbol} <span className="text-label text-dim font-normal">{h.instrument.name}</span>
        </h2>
        <p className="text-caption text-faint">
          {h.price
            ? `${px(h.price)} ${h.instrument.currency} · as of ${h.price_date} · ${SOURCE[h.instrument.exchange]}`
            : h.instrument.exchange === "SBN"
              ? "Valued at face value"
              : "No price yet: valued at cost"}
        </p>
      </header>

      <FundamentalsCard h={h} />
      {h.instrument.exchange === "SBN" ? <Coupons h={h} /> : null}

      {ownPriced(h.instrument.exchange) ? (
        <form
          className="border-outline flex items-center gap-2 border-b px-3 py-2"
          onSubmit={(e) => {
            e.preventDefault();
            const v = close.replace(/[,_ ]/g, "");
            if (Number(v) > 0) setPrice.mutate({ id: h.instrument.id, date: today(), close: v });
          }}
        >
          <Input
            value={close}
            onChange={(e) => setClose(e.target.value)}
            inputMode="decimal"
            placeholder={h.instrument.exchange === "SBN" ? "Price per 1 IDR, e.g. 1.015" : `Today's price (${h.instrument.currency})`}
            aria-label="Today's price"
            className="h-8 font-mono"
          />
          <Button type="submit" size="sm" variant="outline" disabled={!(Number(close.replace(/[,_ ]/g, "")) > 0) || setPrice.isPending}>
            Set price
          </Button>
        </form>
      ) : null}

      {trades.isPending ? (
        <LoadingRows rows={3} className="p-3" />
      ) : trades.isError ? (
        <ErrorState message={errorMessage(trades.error)} onRetry={() => void trades.refetch()} className="m-3" />
      ) : (
        <ul className="divide-outline divide-y">
          {trades.data.map((t) => (
            <li key={t.id} className="group hover:bg-surface-container flex h-10 items-center gap-3 px-3">
              <span className="text-caption text-faint w-12 shrink-0 font-mono">{dateFmt.format(new Date(`${t.date}T00:00:00`))}</span>
              <span className={cn("text-label w-8", t.side === "buy" ? "text-success-strong" : "text-error-strong")}>
                {t.side === "buy" ? "Buy" : "Sell"}
              </span>
              <span className="text-body text-ink flex-1 truncate font-mono">
                {qtyText(h, t.qty, unit)} × {px(t.price)}
              </span>
              <span className="text-caption text-dim hidden truncate sm:block">
                {accounts.find((a) => a.id === t.account_id)?.name}
              </span>
              <Button
                variant="ghost"
                size="icon-xs"
                aria-label="Delete trade"
                className="opacity-0 group-hover:opacity-100 focus-visible:opacity-100"
                disabled={del.isPending}
                onClick={() => del.mutate(t.id)}
              >
                <Trash2 />
              </Button>
            </li>
          ))}
        </ul>
      )}
      <News h={h} />
    </section>
  );
}

type SortKey = "symbol" | "value" | "pnl" | "day";
const COLS: { key?: SortKey; label: string; right?: boolean; wide?: boolean }[] = [
  { key: "symbol", label: "Instrument" },
  { label: "Qty", right: true },
  { label: "Avg cost", right: true, wide: true },
  { label: "Price", right: true },
  { key: "day", label: "Day", right: true, wide: true },
  { key: "value", label: "Value", right: true },
  { key: "pnl", label: "P&L", right: true },
];

const LG = "(min-width: 1024px)";
/** True at the `lg` breakpoint and up, where the detail sits beside the table. */
function useWide() {
  return useSyncExternalStore(
    (l) => {
      const m = window.matchMedia(LG);
      m.addEventListener("change", l);
      return () => m.removeEventListener("change", l);
    },
    () => window.matchMedia(LG).matches,
  );
}

const gain = (x: number | null) => (x === null ? "text-faint" : x >= 0 ? "text-success-strong" : "text-error-strong");

export function HoldingsRoute() {
  const { user } = useAuth();
  const base = user?.base_currency ?? "IDR";
  const holdings = useHoldings();
  const rates = useRates().data ?? { rates: [], asOf: null };
  const unit = usePrefs().idxUnit;
  const hidden = useHidden();
  const wide = useWide();
  const [params, setParams] = useSearchParams();
  const [newTrade, setNewTrade] = useState(false);
  const [sort, setSort] = useState<{ key: SortKey; desc: boolean }>({ key: "value", desc: true });
  useNewShortcut(() => setNewTrade(true));
  const refresh = useMoneyMutation(authedApi.refreshPrices);

  // Every figure in base currency, so rows sort and total across markets.
  const rows = (holdings.data ?? []).map((h) => {
    const value = convert(holdingValue(h), h.instrument.currency, base, rates);
    const cost = convert(h.cost_minor, h.instrument.currency, base, rates);
    return { h, value, pnl: value === null || cost === null ? null : value - cost, ratio: pnl(h), day: dayChange(h) };
  });
  const by = (r: (typeof rows)[number]) =>
    sort.key === "symbol" ? r.h.instrument.symbol : sort.key === "value" ? (r.value ?? -Infinity) : sort.key === "pnl" ? (r.ratio ?? -Infinity) : (r.day ?? -Infinity);
  rows.sort((a, b) => {
    const x = by(a);
    const y = by(b);
    return (x < y ? -1 : x > y ? 1 : 0) * (sort.desc ? -1 : 1);
  });
  const total = rows.reduce((t, r) => t + (r.value ?? 0), 0);
  const totalPnl = rows.reduce((t, r) => t + (r.pnl ?? 0), 0);
  const totalCost = total - totalPnl;
  const picked = params.get("id");
  const selected = rows.find((r) => r.h.instrument.id === picked)?.h ?? (wide ? rows[0]?.h : undefined);
  const pick = (id: string | null) => setParams(id ? { id } : {}, { replace: true });

  const actions = (
    <div className="flex gap-2">
      <Button size="sm" variant="outline" onClick={() => refresh.mutate(undefined)} disabled={refresh.isPending} title="Fetch today's prices">
        <RefreshCw className={cn(refresh.isPending && "animate-spin")} /> Prices
      </Button>
      <Button size="sm" onClick={() => setNewTrade(true)} title="New trade (N)">
        <Plus /> Trade
      </Button>
    </div>
  );

  return (
    <Page title="Holdings" actions={actions}>
      <TradeDialog key={selected?.instrument.id} open={newTrade} onOpenChange={setNewTrade} instrumentId={selected?.instrument.id} />

      {holdings.isPending ? (
        <LoadingRows />
      ) : holdings.isError ? (
        <ErrorState message={errorMessage(holdings.error)} onRetry={() => void holdings.refetch()} />
      ) : rows.length === 0 ? (
        <Empty>No holdings yet. Press N to record your first buy: an IDX or US stock, crypto, an SBN bond, or anything you price yourself.</Empty>
      ) : (
        <div className="border-outline bg-surface grid min-h-[60vh] overflow-hidden rounded-lg border lg:grid-cols-[1fr_22rem]">
          <div className="lg:border-outline overflow-x-auto lg:border-r">
            <table className="w-full text-left">
              <thead className="text-caption text-faint border-outline border-b">
                <tr>
                  {COLS.map((c) => (
                    <th
                      key={c.label}
                      aria-sort={c.key && sort.key === c.key ? (sort.desc ? "descending" : "ascending") : undefined}
                      className={cn("px-3 py-2 font-normal", c.right && "text-right", c.wide && "hidden sm:table-cell")}
                    >
                      {c.key ? (
                        <button
                          type="button"
                          className="hover:text-ink focus-visible:ring-focus-ring inline-flex items-center gap-1 focus-visible:ring-2 focus-visible:outline-none"
                          onClick={() => setSort((o) => ({ key: c.key!, desc: o.key === c.key ? !o.desc : c.key !== "symbol" }))}
                        >
                          {c.label === "Value" ? `Value (${base})` : c.label}
                          {sort.key === c.key ? (sort.desc ? <ChevronDown className="size-3" /> : <ChevronUp className="size-3" />) : null}
                        </button>
                      ) : (
                        c.label
                      )}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody className="divide-outline divide-y">
                {rows.map(({ h, value, pnl: p, ratio, day }) => {
                  const on = h.instrument.id === selected?.instrument.id;
                  return (
                    <tr
                      key={h.instrument.id}
                      onClick={() => pick(h.instrument.id)}
                      className={cn("cursor-pointer", on ? "bg-surface-container-high" : "hover:bg-surface-container")}
                    >
                      <td className="px-3 py-2">
                        {/* The button makes the row reachable by keyboard; the row click is a mouse shortcut. */}
                        <button
                          type="button"
                          aria-current={on}
                          className="focus-visible:ring-focus-ring block text-left focus-visible:ring-2 focus-visible:outline-none"
                        >
                          <span className="text-body text-ink block font-mono">{h.instrument.symbol}</span>
                          <span className="text-caption text-faint block max-w-48 truncate">{h.instrument.name}</span>
                        </button>
                      </td>
                      <td className="text-body text-ink px-3 py-2 text-right font-mono">{hidden ? MASK : qtyText(h, h.qty, unit)}</td>
                      <td className="text-body text-dim hidden px-3 py-2 text-right font-mono sm:table-cell">{px(h.avg_cost)}</td>
                      <td className="text-body text-ink px-3 py-2 text-right font-mono">{h.price ? px(h.price) : "—"}</td>
                      <td className={cn("text-body hidden px-3 py-2 text-right font-mono sm:table-cell", gain(day))}>
                        {day === null ? "—" : signedPct(day)}
                      </td>
                      <td className="px-3 py-2 text-right">
                        {value === null ? (
                          <span className="text-caption text-warning-strong">no {h.instrument.currency} rate</span>
                        ) : (
                          <Amount currency={base} minor={value} size="sm" />
                        )}
                      </td>
                      <td className={cn("px-3 py-2 text-right font-mono", gain(ratio))}>
                        <span className="text-body block">{ratio === null ? "—" : signedPct(ratio)}</span>
                        {p === null || ratio === null ? null : (
                          <Amount currency={base} minor={p} size="sm" showSign className="text-current" />
                        )}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
              <tfoot className="border-outline border-t">
                <tr>
                  <td className="text-label text-ink px-3 py-2 font-semibold">Total</td>
                  <td className="hidden sm:table-cell" colSpan={4} />
                  <td className="sm:hidden" colSpan={2} />
                  <td className="px-3 py-2 text-right">
                    <Amount currency={base} minor={total} size="sm" />
                  </td>
                  <td className={cn("px-3 py-2 text-right font-mono", gain(totalCost > 0 ? totalPnl : null))}>
                    <span className="text-body block">{totalCost > 0 ? signedPct(totalPnl / totalCost) : "—"}</span>
                    <Amount currency={base} minor={totalPnl} size="sm" showSign className="text-current" />
                  </td>
                </tr>
              </tfoot>
            </table>
            {refresh.data?.failed.length ? (
              <p role="status" className="text-caption text-warning-strong px-3 py-2">
                No price from the source for {refresh.data.failed.join(", ")}. Last stored prices are kept.
              </p>
            ) : null}
            {wide && selected ? <PriceSection key={selected.instrument.id} h={selected} /> : null}
          </div>
          {wide ? (
            selected ? <Detail h={selected} /> : null
          ) : (
            <Sheet open={!!selected} onOpenChange={(o) => (o ? null : pick(null))}>
              <SheetContent side="bottom" className="max-h-[85dvh] overflow-y-auto p-0">
                <SheetTitle className="sr-only">{selected?.instrument.symbol}</SheetTitle>
                {selected ? (
                  <>
                    <Detail h={selected} />
                    <PriceSection key={selected.instrument.id} h={selected} />
                  </>
                ) : null}
              </SheetContent>
            </Sheet>
          )}
        </div>
      )}
    </Page>
  );
}
