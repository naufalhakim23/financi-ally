import { Plus } from "lucide-react";
import { useState } from "react";
import { Link } from "react-router";

import { Amount } from "@/components/money";
import { TransactionDialog } from "@/components/money-forms";
import { Empty, Page } from "@/components/page";
import { ErrorState, LoadingRows } from "@/components/states";
import { TransactionList } from "@/components/transaction-list";
import { Button } from "@/components/ui/button";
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
  useRates,
  type Bucket,
} from "@/lib/money";

const BAR = ["bg-chart-1", "bg-chart-2", "bg-chart-3", "bg-chart-4", "bg-chart-5", "bg-chart-6", "bg-chart-7", "bg-chart-8"];

function Stat({ label, currency, minor }: { label: string; currency: string; minor: number }) {
  return (
    <div className="border-outline bg-surface rounded-lg border px-3 py-2">
      <p className="text-caption text-faint">{label}</p>
      <Amount currency={currency} minor={minor} size="base" />
    </div>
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
