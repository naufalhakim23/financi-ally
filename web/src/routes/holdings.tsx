import { convert } from "@financially/domain/fx";
import { couponSchedule } from "@financially/domain/sbn";
import { ExternalLink, Plus, RefreshCw, Trash2 } from "lucide-react";
import { useState } from "react";
import { useSearchParams } from "react-router";

import { Amount } from "@/components/money";
import { TradeDialog } from "@/components/money-forms";
import { Empty, Page } from "@/components/page";
import { ErrorState, LoadingRows } from "@/components/states";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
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
  useNews,
  useTrades,
} from "@/lib/money";
import { LOT, usePrefs } from "@/lib/prefs";
import { cn } from "@/lib/utils";

const num = (s: string) => Number(s).toLocaleString(undefined, { maximumFractionDigits: 8 });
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
              {news.data.items.map((n) => (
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
            </ul>
          )}
        </>
      )}
    </div>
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
          {h.price ? `Last ${num(h.price)} ${h.instrument.currency} on ${h.price_date}` : "No price yet: valued at cost"}
        </p>
      </header>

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
                {qtyText(h, t.qty, unit)} × {num(t.price)}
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

export function HoldingsRoute() {
  const { user } = useAuth();
  const base = user?.base_currency ?? "IDR";
  const holdings = useHoldings();
  const rates = useRates().data ?? { rates: [], asOf: null };
  const unit = usePrefs().idxUnit;
  const [params, setParams] = useSearchParams();
  const [newTrade, setNewTrade] = useState(false);
  useNewShortcut(() => setNewTrade(true));
  const refresh = useMoneyMutation(authedApi.refreshPrices);

  const list = holdings.data ?? [];
  const selected = list.find((h) => h.instrument.id === params.get("id")) ?? list[0];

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
      ) : list.length === 0 ? (
        <Empty>No holdings yet. Press N to record your first buy: an IDX or US stock, crypto, an SBN bond, or anything you price yourself.</Empty>
      ) : (
        <div className="border-outline bg-surface grid min-h-[60vh] overflow-hidden rounded-lg border lg:grid-cols-[1fr_22rem]">
          <div className="overflow-x-auto lg:border-outline lg:border-r">
            <table className="w-full text-left">
              <thead className="text-caption text-faint border-outline border-b">
                <tr>
                  <th className="px-3 py-2 font-normal">Instrument</th>
                  <th className="px-3 py-2 text-right font-normal">Qty</th>
                  <th className="px-3 py-2 text-right font-normal">Avg cost</th>
                  <th className="px-3 py-2 text-right font-normal">Price</th>
                  <th className="px-3 py-2 text-right font-normal">Value ({base})</th>
                  <th className="px-3 py-2 text-right font-normal">P&amp;L</th>
                </tr>
              </thead>
              <tbody className="divide-outline divide-y">
                {list.map((h) => {
                  const v = convert(holdingValue(h), h.instrument.currency, base, rates);
                  const r = pnl(h);
                  const on = h.instrument.id === selected?.instrument.id;
                  return (
                    <tr
                      key={h.instrument.id}
                      onClick={() => setParams({ id: h.instrument.id }, { replace: true })}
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
                      <td className="text-body text-ink px-3 py-2 text-right font-mono">{qtyText(h, h.qty, unit)}</td>
                      <td className="text-body text-dim px-3 py-2 text-right font-mono">{num(h.avg_cost)}</td>
                      <td className="text-body text-ink px-3 py-2 text-right font-mono">{h.price ? num(h.price) : "—"}</td>
                      <td className="px-3 py-2 text-right">
                        {v === null ? (
                          <span className="text-caption text-warning-strong">no {h.instrument.currency} rate</span>
                        ) : (
                          <Amount currency={base} minor={v} size="sm" />
                        )}
                      </td>
                      <td
                        className={cn(
                          "text-body px-3 py-2 text-right font-mono",
                          r === null ? "text-faint" : r >= 0 ? "text-success-strong" : "text-error-strong",
                        )}
                      >
                        {r === null ? "—" : `${r >= 0 ? "+" : ""}${(r * 100).toFixed(1)}%`}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
            {refresh.data?.failed.length ? (
              <p role="status" className="text-caption text-warning-strong px-3 py-2">
                No price from the source for {refresh.data.failed.join(", ")}. Last stored prices are kept.
              </p>
            ) : null}
          </div>
          {selected ? <Detail h={selected} /> : null}
        </div>
      )}
    </Page>
  );
}
