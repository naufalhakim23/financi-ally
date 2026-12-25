// TradingView's lightweight-charts, themed from the app's CSS variables.
// Each chart is rebuilt when its data or the theme changes: simpler than
// diffing series, and these charts have at most a few thousand points.

import {
  AreaSeries,
  CandlestickSeries,
  ColorType,
  createChart,
  createSeriesMarkers,
  HistogramSeries,
  LineSeries,
  LineStyle,
  type IChartApi,
  type SeriesMarker,
  type Time,
} from "lightweight-charts";
import { useEffect, useRef } from "react";

import { MASK, useHidden } from "@/components/money";
import type { Chart, Trade } from "@/lib/api";
import { useTheme } from "@/lib/theme";
import { cn } from "@/lib/utils";

function palette() {
  const css = getComputedStyle(document.documentElement);
  const v = (name: string) => css.getPropertyValue(name).trim();
  return {
    bg: v("--surface"),
    text: v("--faint"),
    grid: v("--outline-variant"),
    edge: v("--outline"),
    up: v("--success"),
    down: v("--error"),
    accent: v("--chart-1"),
    muted: v("--dim"),
    font: css.fontFamily,
  };
}
type Palette = ReturnType<typeof palette>;

// 71164699.97 reads as 71.2M on the axis; small prices keep their decimals.
const compact = new Intl.NumberFormat(undefined, { notation: "compact", maximumFractionDigits: 1 });
const plain = new Intl.NumberFormat(undefined, { maximumFractionDigits: 2 });
const priceFormatter = (p: number) => (Math.abs(p) >= 100_000 ? compact.format(p) : plain.format(p));

/** Mounts a chart in a div, runs build on it, and tears it down on change. */
function useChart(build: (chart: IChartApi, c: Palette) => void, deps: unknown[], mask = false) {
  const ref = useRef<HTMLDivElement>(null);
  const { pref } = useTheme();
  useEffect(() => {
    if (!ref.current) return;
    const c = palette();
    const chart = createChart(ref.current, {
      autoSize: true,
      layout: { background: { type: ColorType.Solid, color: c.bg }, textColor: c.text, fontFamily: c.font, fontSize: 11 },
      grid: { vertLines: { color: c.grid }, horzLines: { color: c.grid } },
      rightPriceScale: { borderColor: c.edge },
      timeScale: { borderColor: c.edge },
      localization: { priceFormatter: mask ? () => MASK : priceFormatter },
      crosshair: { horzLine: { labelBackgroundColor: c.muted }, vertLine: { labelBackgroundColor: c.muted } },
    });
    build(chart, c);
    return () => chart.remove();
    // eslint-disable-next-line react-hooks/exhaustive-deps -- deps are the caller's
  }, [pref, mask, ...deps]);
  return ref;
}

const RANGES = [
  { label: "1M", months: 1 },
  { label: "6M", months: 6 },
  { label: "1Y", months: 12 },
  { label: "5Y", months: 60 },
] as const;
export type Range = (typeof RANGES)[number]["label"] | "Since buy" | "All";

const monthsBefore = (iso: string, m: number) => {
  const d = new Date(`${iso}T00:00:00Z`);
  d.setUTCMonth(d.getUTCMonth() - m);
  return d.toISOString().slice(0, 10);
};

/** Candles (or a close line) with volume, the user's trades as markers, and avg cost as a dashed line. */
export function PriceChart({
  chart: data,
  trades,
  avgCost,
  range,
  className,
}: {
  chart: Chart;
  trades: Trade[];
  avgCost: number | null;
  range: Range;
  className?: string;
}) {
  const ref = useChart(
    (chart, c) => {
      const bars = data.candles;
      if (!bars.length) return;
      const main = data.ohlc
        ? chart.addSeries(CandlestickSeries, { upColor: c.up, downColor: c.down, wickUpColor: c.up, wickDownColor: c.down, borderVisible: false })
        : chart.addSeries(LineSeries, { color: c.accent, lineWidth: 2 });
      main.setData(
        data.ohlc
          ? bars.map((b) => ({ time: b.date as Time, open: b.open, high: b.high, low: b.low, close: b.close }))
          : bars.map((b) => ({ time: b.date as Time, value: b.close })),
      );
      main.priceScale().applyOptions({ scaleMargins: { top: 0.08, bottom: data.ohlc ? 0.24 : 0.08 } });
      if (data.ohlc) {
        const vol = chart.addSeries(HistogramSeries, { priceScaleId: "", priceFormat: { type: "volume" }, lastValueVisible: false, priceLineVisible: false });
        vol.priceScale().applyOptions({ scaleMargins: { top: 0.8, bottom: 0 } });
        vol.setData(bars.map((b) => ({ time: b.date as Time, value: b.volume ?? 0, color: `${b.close >= b.open ? c.up : c.down}55` })));
      }
      if (avgCost) main.createPriceLine({ price: avgCost, color: c.muted, lineStyle: LineStyle.Dashed, lineWidth: 1, title: "avg cost" });

      // A trade on a weekend or holiday sits on the next trading day.
      const first = bars[0]!.date;
      const markers: SeriesMarker<Time>[] = trades
        .filter((t) => t.date >= first)
        .map((t) => {
          const at = bars.find((b) => b.date >= t.date)?.date ?? bars[bars.length - 1]!.date;
          const buy = t.side === "buy";
          return {
            time: at as Time,
            position: buy ? ("belowBar" as const) : ("aboveBar" as const),
            shape: buy ? ("arrowUp" as const) : ("arrowDown" as const),
            color: buy ? c.up : c.down,
            text: buy ? "B" : "S",
          };
        })
        .sort((a, b) => (a.time < b.time ? -1 : a.time > b.time ? 1 : 0));
      createSeriesMarkers(main, markers);

      const last = bars[bars.length - 1]!.date;
      const sinceBuy = trades.length ? trades.reduce((m, t) => (t.date < m ? t.date : m), trades[0]!.date) : first;
      const months = RANGES.find((r) => r.label === range)?.months;
      const from = months ? monthsBefore(last, months) : sinceBuy;
      chart.timeScale().setVisibleRange({ from: (from < first ? first : from) as Time, to: last as Time });
    },
    [data, trades, avgCost, range],
  );
  return <div ref={ref} className={cn("h-72 w-full", className)} />;
}

/** 1M … 5Y plus one full-range option: "Since buy" on a holding, "All" on the portfolio. */
export function RangePicker({ value, onChange, full }: { value: Range; onChange: (r: Range) => void; full: "Since buy" | "All" }) {
  const all: Range[] = [...RANGES.map((r) => r.label), full];
  return (
    <div role="group" aria-label="Chart range" className="flex gap-1">
      {all.map((r) => (
        <button
          key={r}
          type="button"
          aria-pressed={value === r}
          onClick={() => onChange(r)}
          className={cn(
            "text-caption focus-visible:ring-focus-ring rounded px-1.5 py-0.5 focus-visible:ring-2 focus-visible:outline-none",
            value === r ? "bg-surface-container-high text-ink" : "text-faint hover:text-ink",
          )}
        >
          {r}
        </button>
      ))}
    </div>
  );
}

export type LinePoint = { date: string; value: number };

/** Lines over time, masked while balances are hidden. The first line is filled; the rest are dashed references. */
export function LinesChart({
  lines,
  range,
  className,
}: {
  lines: { label: string; points: LinePoint[]; tone?: "accent" | "muted" }[];
  range?: Range;
  className?: string;
}) {
  const hidden = useHidden();
  const ref = useChart(
    (chart, c) => {
      lines.forEach((l, i) => {
        const color = l.tone === "muted" ? c.muted : c.accent;
        const s =
          i === 0
            ? chart.addSeries(AreaSeries, { lineColor: color, topColor: `${color}44`, bottomColor: `${color}05`, lineWidth: 2, title: l.label })
            : chart.addSeries(LineSeries, { color, lineWidth: 1, lineStyle: LineStyle.Dashed, title: l.label, lastValueVisible: false, priceLineVisible: false });
        s.setData(l.points.map((p) => ({ time: p.date as Time, value: p.value })));
      });
      const pts = lines[0]?.points ?? [];
      const months = RANGES.find((r) => r.label === range)?.months;
      if (months && pts.length) {
        const first = pts[0]!.date;
        const last = pts[pts.length - 1]!.date;
        const from = monthsBefore(last, months);
        chart.timeScale().setVisibleRange({ from: (from < first ? first : from) as Time, to: last as Time });
      } else chart.timeScale().fitContent();
    },
    [lines, range],
    hidden,
  );
  return <div ref={ref} className={cn("h-64 w-full", className)} />;
}
