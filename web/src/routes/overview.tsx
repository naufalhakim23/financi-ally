import { projectCone } from "@financially/domain/projection";
import { Plus } from "lucide-react";
import { useMemo, useState } from "react";
import { Link } from "react-router";

import { LinesChart } from "@/components/charts";
import { Amount } from "@/components/money";
import { TransactionDialog } from "@/components/money-forms";
import { Empty, Page } from "@/components/page";
import { ErrorState, LoadingRows } from "@/components/states";
import { TransactionList } from "@/components/transaction-list";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { authedApi } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import {
  BUCKET_LABEL,
  errorMessage,
  netWorth,
  useAccounts,
  useHoldings,
  useMoneyMutation,
  useNewShortcut,
  usePortfolioHistory,
  useRates,
  type Bucket,
} from "@/lib/money";
import { cn } from "@/lib/utils";

const BAR = ["bg-chart-1", "bg-chart-2", "bg-chart-3", "bg-chart-4", "bg-chart-5", "bg-chart-6", "bg-chart-7", "bg-chart-8"];

function Stat({ label, currency, minor }: { label: string; currency: string; minor: number }) {
  return (
    <div className="border-outline bg-surface rounded-lg border px-3 py-2">
      <p className="text-caption text-faint">{label}</p>
      <Amount currency={currency} minor={minor} size="base" />
    </div>
  );
}

const fmt = (n: number, currency: string) => Intl.NumberFormat(undefined, { style: "currency", currency, maximumFractionDigits: 0 }).format(n);

function addMonths(iso: string, m: number) {
  const d = new Date(`${iso}T00:00:00Z`);
  d.setUTCMonth(d.getUTCMonth() + m);
  return d.toISOString().slice(0, 10);
}

/** Market value of the holdings since the first trade, against what was put in. */
function PortfolioSection({ base }: { base: string }) {
  const h = usePortfolioHistory(base);
  const [years, setYears] = useState(5);
  const [monthly, setMonthly] = useState("");
  const lines = useMemo(() => {
    const p = h.data?.points ?? [];
    return [
      { label: "Value", points: p.map((x) => ({ date: x.date, value: x.value })) },
      { label: "Put in", points: p.map((x) => ({ date: x.date, value: x.invested })), tone: "muted" as const },
    ];
  }, [h.data]);
  const top = Number(monthly.replace(/[,_ ]/g, "")) || 0;
  const cone = useMemo(() => {
    const d = h.data;
    const last = d?.points.at(-1);
    if (!d || !last || d.sample_days < 90) return null;
    const c = projectCone(last.value, top, years, d.drift, d.volatility);
    const at = (m: number) => addMonths(last.date, m);
    return {
      end: c.at(-1)!,
      lines: [
        { label: "Middle", points: c.map((x) => ({ date: at(x.month), value: x.mid })) },
        { label: "High", points: c.map((x) => ({ date: at(x.month), value: x.high })) },
        { label: "Low", points: c.map((x) => ({ date: at(x.month), value: x.low })) },
        { label: "Put in", points: c.map((x) => ({ date: at(x.month), value: x.invested })), tone: "muted" as const },
      ],
    };
  }, [h.data, top, years]);

  if (h.isPending) return <LoadingRows rows={4} />;
  if (h.isError) return <ErrorState message={errorMessage(h.error)} onRetry={() => void h.refetch()} />;
  const d = h.data;
  const last = d.points.at(-1);
  if (!last) return null;
  const gain = last.value - last.invested;

  return (
    <>
      <section className="border-outline bg-surface overflow-hidden rounded-lg border">
        <header className="border-outline flex flex-wrap items-baseline justify-between gap-2 border-b px-3 py-2">
          <h2 className="text-label text-ink font-semibold">Portfolio since {d.points[0]!.date}</h2>
          <p className="text-caption text-dim">
            {fmt(last.value, base)} now, {fmt(last.invested, base)} put in,{" "}
            <span className={gain >= 0 ? "text-success-strong" : "text-error-strong"}>
              {gain >= 0 ? "+" : ""}
              {fmt(gain, base)}
            </span>
          </p>
        </header>
        <LinesChart lines={lines} />
        {d.missing.length ? (
          <p className="text-caption text-warning-strong px-3 py-2">No price history for {d.missing.join(", ")}: valued at the last trade price.</p>
        ) : null}
      </section>

      <section className="border-outline bg-surface overflow-hidden rounded-lg border">
        <header className="border-outline flex flex-wrap items-center justify-between gap-2 border-b px-3 py-2">
          <h2 className="text-label text-ink font-semibold">
            Scenario <span className="text-caption text-faint font-normal">not a forecast</span>
          </h2>
          <div className="flex items-center gap-2">
            <Input
              value={monthly}
              onChange={(e) => setMonthly(e.target.value)}
              inputMode="decimal"
              placeholder={`${base}/month`}
              aria-label="Monthly top-up"
              className="h-7 w-44 font-mono"
            />
            <div role="group" aria-label="Years" className="flex gap-1">
              {[1, 5, 10].map((y) => (
                <button
                  key={y}
                  type="button"
                  aria-pressed={years === y}
                  onClick={() => setYears(y)}
                  className={cn(
                    "text-caption focus-visible:ring-focus-ring rounded px-1.5 py-0.5 focus-visible:ring-2 focus-visible:outline-none",
                    years === y ? "bg-surface-container-high text-ink" : "text-faint hover:text-ink",
                  )}
                >
                  {y}Y
                </button>
              ))}
            </div>
          </div>
        </header>
        {cone ? (
          <>
            <LinesChart lines={cone.lines} />
            <p className="text-caption text-dim px-3 py-2">
              In {years} {years === 1 ? "year" : "years"}: {fmt(cone.end.low, base)} to {fmt(cone.end.high, base)}, middle {fmt(cone.end.mid, base)}, from{" "}
              {fmt(cone.end.invested, base)} put in. Today's mix held as it is, moving like its last {Math.round(d.sample_days / 30)} months (
              {(d.drift * 100).toFixed(1)}% a year, {(d.volatility * 100).toFixed(0)}% volatility). 8 in 10 outcomes land inside the band.
            </p>
          </>
        ) : (
          <p className="text-caption text-dim px-3 py-3">Not enough shared price history across your holdings to project yet.</p>
        )}
      </section>
    </>
  );
}

export function OverviewRoute() {
  const { user } = useAuth();
  const base = user?.base_currency ?? "IDR";
  const accounts = useAccounts();
  const rates = useRates();
  const holdings = useHoldings();
  const [newTx, setNewTx] = useState(false);
  useNewShortcut(() => setNewTx(true));
  const refreshRates = useMoneyMutation(authedApi.refreshFxRates);

  if (accounts.isPending || rates.isPending || holdings.isPending) return <Page title="Overview"><LoadingRows /></Page>;
  if (accounts.isError) {
    return (
      <Page title="Overview">
        <ErrorState message={errorMessage(accounts.error)} onRetry={() => void accounts.refetch()} />
      </Page>
    );
  }
  if (accounts.data.length === 0 && !holdings.data?.length) {
    return (
      <Page title="Overview">
        <Empty>
          Add an account to see your net worth. <Link to="/app/accounts" className="text-primary underline">Go to Accounts</Link>
        </Empty>
      </Page>
    );
  }

  const nw = netWorth(accounts.data, holdings.data ?? [], base, rates.data ?? { rates: [], asOf: null });
  // Allocation shows what you own; debts are already netted in the total.
  const slices = (Object.entries(nw.byKind) as [Bucket, number][]).filter(([, v]) => v > 0).sort((a, b) => b[1] - a[1]);

  return (
    <Page
      title="Overview"
      actions={
        <Button size="sm" onClick={() => setNewTx(true)} title="New transaction (N)">
          <Plus /> Transaction
        </Button>
      }
    >
      <TransactionDialog open={newTx} onOpenChange={setNewTx} />

      <section className="space-y-3">
        <div>
          <p className="text-caption text-faint">Net worth</p>
          <Amount currency={base} minor={nw.total} size="hero" />
          {rates.data?.asOf ? <p className="text-caption text-faint">FX as of {rates.data.asOf}</p> : null}
        </div>

        {nw.unconverted.length ? (
          <div role="status" className="border-warning-edge bg-warning-wash text-warning-strong text-label flex items-center gap-3 rounded-lg border px-3 py-2">
            <span className="flex-1">
              Left out, no {base} rate yet: {nw.unconverted.map((a) => `${a.name} (${a.currency})`).join(", ")}
            </span>
            <Button size="xs" variant="outline" disabled={refreshRates.isPending} onClick={() => refreshRates.mutate(undefined)}>
              Fetch rates
            </Button>
          </div>
        ) : null}

        <div className="grid grid-cols-2 gap-3 sm:max-w-md">
          <Stat label="Assets" currency={base} minor={nw.assets} />
          <Stat label="Liabilities" currency={base} minor={nw.liabilities} />
        </div>

        {nw.assets > 0 ? (
          <div className="space-y-2">
            <div className="flex h-2 overflow-hidden rounded-full" role="img" aria-label="Allocation by account type">
              {slices.map(([k, v], i) => (
                <div key={k} className={BAR[i % BAR.length]} style={{ width: `${(v / nw.assets) * 100}%` }} />
              ))}
            </div>
            <ul className="text-caption text-dim flex flex-wrap gap-x-4 gap-y-1">
              {slices.map(([k, v], i) => (
                <li key={k} className="flex items-center gap-1.5">
                  <span className={`size-2 rounded-full ${BAR[i % BAR.length]}`} />
                  {BUCKET_LABEL[k]} {Math.round((v / nw.assets) * 100)}%
                </li>
              ))}
            </ul>
          </div>
        ) : null}
      </section>

      {holdings.data?.length ? <PortfolioSection base={base} /> : null}

      <section className="border-outline bg-surface overflow-hidden rounded-lg border">
        <header className="border-outline flex items-center justify-between border-b px-3 py-2">
          <h2 className="text-label text-ink font-semibold">Recent transactions</h2>
          <Link to="/app/accounts" className="text-caption text-dim hover:text-ink">
            All accounts
          </Link>
        </header>
        <TransactionList limit={10} empty="Nothing recorded yet. Press N to add a transaction." />
      </section>
    </Page>
  );
}
