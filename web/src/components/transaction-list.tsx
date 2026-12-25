import { ArrowLeftRight, Trash2 } from "lucide-react";

import { Amount } from "@/components/money";
import { ErrorState, LoadingRows } from "@/components/states";
import { Button } from "@/components/ui/button";
import { authedApi } from "@/lib/api";
import { errorMessage, useAccounts, useCategories, useMoneyMutation, useTransactions } from "@/lib/money";

const dateFmt = new Intl.DateTimeFormat(undefined, { day: "numeric", month: "short" });

/** Dense, Orca-style rows: date · what · account · amount. */
export function TransactionList({ accountId, limit, empty }: { accountId?: string; limit?: number; empty: string }) {
  const txs = useTransactions(accountId, limit);
  const accounts = useAccounts().data ?? [];
  const categories = useCategories().data ?? [];
  const del = useMoneyMutation(authedApi.deleteTransaction);

  if (txs.isPending) return <LoadingRows rows={3} className="p-3" />;
  if (txs.isError) return <ErrorState message={errorMessage(txs.error)} onRetry={() => void txs.refetch()} className="m-3" />;
  if (txs.data.length === 0) return <p className="text-body text-dim px-3 py-8 text-center">{empty}</p>;

  return (
    <ul className="divide-outline divide-y">
      {txs.data.map((t) => {
        const acct = accounts.find((a) => a.id === t.account_id);
        const cat = categories.find((c) => c.id === t.category_id);
        const title = t.note || cat?.name || (t.transfer_id ? "Transfer" : "Uncategorized");
        return (
          <li key={t.id} className="group hover:bg-surface-container flex h-10 items-center gap-3 px-3">
            <span className="text-caption text-faint tabular w-12 shrink-0 font-mono">
              {dateFmt.format(new Date(`${t.date}T00:00:00`))}
            </span>
            <span className="text-body text-ink flex min-w-0 flex-1 items-center gap-1.5 truncate">
              {t.transfer_id ? <ArrowLeftRight className="text-faint size-3.5 shrink-0" /> : null}
              <span className="truncate">{title}</span>
              {t.note && cat ? <span className="text-caption text-faint truncate">{cat.name}</span> : null}
            </span>
            {!accountId && acct ? <span className="text-caption text-dim hidden truncate sm:block">{acct.name}</span> : null}
            <Amount currency={acct?.currency ?? ""} minor={t.amount_minor} tone="flow" size="sm" showSign />
            <Button
              variant="ghost"
              size="icon-xs"
              aria-label={t.transfer_id ? "Delete transfer (both sides)" : "Delete transaction"}
              className="opacity-0 group-hover:opacity-100 focus-visible:opacity-100"
              disabled={del.isPending}
              onClick={() => del.mutate(t.id)}
            >
              <Trash2 />
            </Button>
          </li>
        );
      })}
    </ul>
  );
}
