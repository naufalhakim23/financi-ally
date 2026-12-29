import { Archive, ArchiveRestore, FileUp, Plus, Scale, Trash2 } from "lucide-react";
import { useState } from "react";
import { useSearchParams } from "react-router";

import { Amount } from "@/components/money";
import { ImportDialog } from "@/components/import-dialog";
import { TradeImportDialog } from "@/components/trade-import-dialog";
import { AccountDialog, BalanceDialog, TransactionDialog } from "@/components/money-forms";
import { Empty, Page } from "@/components/page";
import { ErrorState, LoadingRows } from "@/components/states";
import { TransactionList } from "@/components/transaction-list";
import { Button } from "@/components/ui/button";
import { authedApi } from "@/lib/api";
import { errorMessage, KIND_LABEL, useAccounts, useMoneyMutation, useNewShortcut } from "@/lib/money";
import { cn } from "@/lib/utils";

export function AccountsRoute() {
  const accounts = useAccounts();
  const [params, setParams] = useSearchParams();
  const [newAccount, setNewAccount] = useState(false);
  const [newTx, setNewTx] = useState(false);
  const [reconcile, setReconcile] = useState(false);
  const [importing, setImporting] = useState(false);
  const [importingTrades, setImportingTrades] = useState(false);
  useNewShortcut(() => setNewTx(true));

  const update = useMoneyMutation(({ id, archived }: { id: string; archived: boolean }) =>
    authedApi.updateAccount(id, { archived }),
  );
  const remove = useMoneyMutation(authedApi.deleteAccount, { onSuccess: () => setParams({}) });

  const list = accounts.data ?? [];
  const selected = list.find((a) => a.id === params.get("id")) ?? list.find((a) => !a.archived);
  const select = (id: string) => setParams({ id }, { replace: true });

  const actions = (
    <div className="flex gap-2">
      <Button size="sm" variant="outline" onClick={() => setNewAccount(true)}>
        <Plus /> Account
      </Button>
      <Button size="sm" onClick={() => setNewTx(true)} disabled={!selected} title="New transaction (N)">
        <Plus /> Transaction
      </Button>
    </div>
  );

  return (
    <Page title="Accounts" actions={actions}>
      <AccountDialog open={newAccount} onOpenChange={setNewAccount} onCreated={(a) => select(a.id)} />
      {selected ? <TransactionDialog key={selected.id} open={newTx} onOpenChange={setNewTx} accountId={selected.id} /> : null}
      {selected ? <ImportDialog key={`i-${selected.id}`} open={importing} onOpenChange={setImporting} account={selected} /> : null}
      {selected ? (
        <TradeImportDialog key={`t-${selected.id}`} open={importingTrades} onOpenChange={setImportingTrades} account={selected} />
      ) : null}
      {selected ? <BalanceDialog key={`b-${selected.id}`} open={reconcile} onOpenChange={setReconcile} account={selected} /> : null}

      {accounts.isPending ? (
        <LoadingRows />
      ) : accounts.isError ? (
        <ErrorState message={errorMessage(accounts.error)} onRetry={() => void accounts.refetch()} />
      ) : list.length === 0 ? (
        <Empty>No accounts yet. Add your bank, e-wallet or cash to start.</Empty>
      ) : (
        <div className="border-outline bg-surface grid min-h-[60vh] overflow-hidden rounded-lg border md:grid-cols-[16rem_1fr]">
          <ul className="border-outline md:border-r">
            {list.map((a) => (
              <li key={a.id}>
                <button
                  type="button"
                  onClick={() => select(a.id)}
                  aria-current={a.id === selected?.id}
                  className={cn(
                    "flex w-full items-center gap-2 px-3 py-2 text-left transition-colors",
                    "focus-visible:ring-focus-ring focus-visible:ring-2 focus-visible:outline-none focus-visible:ring-inset",
                    a.id === selected?.id ? "bg-surface-container-high" : "hover:bg-surface-container",
                    a.archived && "opacity-50",
                  )}
                >
                  <span className="min-w-0 flex-1">
                    <span className="text-body text-ink block truncate">{a.name}</span>
                    <span className="text-caption text-faint block">
                      {KIND_LABEL[a.kind]}
                      {a.archived ? " · archived" : ""}
                    </span>
                  </span>
                  <Amount currency={a.currency} minor={a.balance_minor} size="sm" />
                </button>
              </li>
            ))}
          </ul>

          {selected ? (
            <section className="min-w-0">
              <header className="border-outline flex items-center gap-3 border-b px-3 py-2">
                <div className="min-w-0 flex-1">
                  <h2 className="text-body-lg text-ink truncate font-semibold">{selected.name}</h2>
                  <Amount currency={selected.currency} minor={selected.balance_minor} size="lg" />
                </div>
                <Button size="sm" variant="outline" onClick={() => setImporting(true)} title="Import a bank statement CSV or a receipt picture">
                  <FileUp /> Import
                </Button>
                {["brokerage", "crypto_wallet"].includes(selected.kind) ? (
                  <Button size="sm" variant="outline" onClick={() => setImportingTrades(true)} title="Import a broker trade history CSV">
                    <FileUp /> Import trades
                  </Button>
                ) : null}
                <Button size="sm" variant="outline" onClick={() => setReconcile(true)} title="Type the balance your bank app shows">
                  <Scale /> Update balance
                </Button>
                <Button
                  variant="ghost"
                  size="icon-sm"
                  aria-label={selected.archived ? "Unarchive account" : "Archive account"}
                  title={selected.archived ? "Unarchive" : "Archive"}
                  onClick={() => update.mutate({ id: selected.id, archived: !selected.archived })}
                >
                  {selected.archived ? <ArchiveRestore /> : <Archive />}
                </Button>
                <Button
                  variant="ghost"
                  size="icon-sm"
                  aria-label="Delete account"
                  title="Delete (only while it has no transactions)"
                  onClick={() => {
                    if (confirm(`Delete ${selected.name}?`)) remove.mutate(selected.id);
                  }}
                >
                  <Trash2 />
                </Button>
              </header>
              <TransactionList accountId={selected.id} empty="No transactions yet. Press N to add one." />
            </section>
          ) : null}
        </div>
      )}
    </Page>
  );
}
