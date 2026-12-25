import { ArrowLeftRight, CandlestickChart, Trash2 } from "lucide-react";

import { Amount } from "@/components/money";
import { ErrorState, LoadingRows } from "@/components/states";
import { Button } from "@/components/ui/button";
import { authedApi } from "@/lib/api";
import { scale } from "@financially/domain/money";
import { errorMessage, useAccounts, useCategories, useInstruments, useMoneyMutation, useTrades, useTransactions } from "@/lib/money";

const dateFmt = new Intl.DateTimeFormat(undefined, { day: "numeric", month: "short" });

type Row = {
  id: string;
  date: string;
  title: string;
  meta?: string;
  account?: string;
  currency: string;
  minor: number;
  icon?: "transfer" | "trade";
  remove: () => void;
  removeLabel: string;
};

/**
 * Dense, Orca-style rows: date · what · account · amount. `withTrades` mixes
 * in trades that did not book a cash leg, so a portfolio without cash moves
 * still shows its activity.
 */
export function TransactionList({
  accountId,
  limit,
  empty,
  withTrades = false,
}: {
  accountId?: string;
  limit?: number;
  empty: string;
  withTrades?: boolean;
}) {
  const txs = useTransactions(accountId, limit);
  const trades = useTrades();
  const instruments = useInstruments().data ?? [];
  const accounts = useAccounts().data ?? [];
  const categories = useCategories().data ?? [];
  const delTx = useMoneyMutation(authedApi.deleteTransaction);
  const delTrade = useMoneyMutation(authedApi.deleteTrade);

  if (txs.isPending || (withTrades && trades.isPending)) return <LoadingRows rows={3} className="p-3" />;
  if (txs.isError) return <ErrorState message={errorMessage(txs.error)} onRetry={() => void txs.refetch()} className="m-3" />;

  const acct = (id: string) => accounts.find((a) => a.id === id);
  const rows: Row[] = txs.data.map((t) => {
    const cat = categories.find((c) => c.id === t.category_id);
    return {
      id: t.id,
      date: t.date,
      title: t.note || cat?.name || (t.transfer_id ? "Transfer" : "Uncategorized"),
      meta: t.note && cat ? cat.name : undefined,
      account: acct(t.account_id)?.name,
      currency: acct(t.account_id)?.currency ?? "",
      minor: t.amount_minor,
      icon: t.transfer_id ? "transfer" : undefined,
      remove: () => delTx.mutate(t.id),
      removeLabel: t.transfer_id ? "Delete transfer (both sides)" : "Delete transaction",
    };
  });
  if (withTrades) {
    for (const t of trades.data ?? []) {
      const inst = instruments.find((i) => i.id === t.instrument_id);
      if (t.cash_transaction_id || !inst) continue; // its cash leg is already a row
      // Display only: a float is fine for a row that books nothing.
      const gross = Math.round(Number(t.qty) * Number(t.price) * 10 ** scale(inst.currency));
      rows.push({
        id: t.id,
        date: t.date,
        title: `${t.side === "buy" ? "Buy" : "Sell"} ${Number(t.qty).toLocaleString()} ${inst.symbol}`,
        account: acct(t.account_id)?.name,
        currency: inst.currency,
        minor: t.side === "buy" ? -gross : gross,
        icon: "trade",
        remove: () => delTrade.mutate(t.id),
        removeLabel: "Delete trade",
      });
    }
    rows.sort((a, b) => (a.date < b.date ? 1 : a.date > b.date ? -1 : 0));
  }
  const shown = limit ? rows.slice(0, limit) : rows;
  if (shown.length === 0) return <p className="text-body text-dim px-3 py-8 text-center">{empty}</p>;

  return (
    <ul className="divide-outline divide-y">
      {shown.map((r) => (
        <li key={r.id} className="group hover:bg-surface-container flex h-10 items-center gap-3 px-3">
          <span className="text-caption text-faint tabular w-12 shrink-0 font-mono">{dateFmt.format(new Date(`${r.date}T00:00:00`))}</span>
          <span className="text-body text-ink flex min-w-0 flex-1 items-center gap-1.5 truncate">
            {r.icon === "transfer" ? <ArrowLeftRight className="text-faint size-3.5 shrink-0" /> : null}
            {r.icon === "trade" ? <CandlestickChart className="text-faint size-3.5 shrink-0" /> : null}
            <span className="truncate">{r.title}</span>
            {r.meta ? <span className="text-caption text-faint truncate">{r.meta}</span> : null}
          </span>
          {!accountId && r.account ? <span className="text-caption text-dim hidden truncate sm:block">{r.account}</span> : null}
          <Amount currency={r.currency} minor={r.minor} tone={r.icon === "trade" ? "plain" : "flow"} size="sm" showSign />
          <Button
            variant="ghost"
            size="icon-xs"
            aria-label={r.removeLabel}
            className="opacity-0 group-hover:opacity-100 focus-visible:opacity-100"
            disabled={delTx.isPending || delTrade.isPending}
            onClick={r.remove}
          >
            <Trash2 />
          </Button>
        </li>
      ))}
    </ul>
  );
}
