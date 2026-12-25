import { toMinor } from "@financially/domain/money";
import { useId, useState, type ReactNode } from "react";

import { Field } from "@/components/field";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { SegmentedControl } from "@/components/ui/segmented-control";
import { authedApi, type Account, type AccountKind } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import { KIND_LABEL, KINDS, isLiability, today, useAccounts, useCategories, useMoneyMutation } from "@/lib/money";
import { cn } from "@/lib/utils";

// ponytail: native <select> instead of the radix Select; it is keyboard- and
// screen-reader-correct for free and these lists are short.
const selectClass =
  "border-input dark:bg-input/30 h-9 w-full rounded-md border bg-transparent px-2 text-sm outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50";

function SelectField({ label, children, ...props }: React.ComponentProps<"select"> & { label: string }) {
  const id = useId();
  return (
    <div className="space-y-1.5">
      <label htmlFor={id} className="text-label text-ink">
        {label}
      </label>
      <select id={id} className={selectClass} {...props}>
        {children}
      </select>
    </div>
  );
}

/** Parse a typed amount at the currency's scale; null + message when it isn't one. */
function parseAmount(currency: string, raw: string): { minor: number | null; error: string | null } {
  if (!raw.trim()) return { minor: null, error: null };
  try {
    const minor = toMinor(currency, raw.replace(/[,_ ]/g, ""));
    return minor > 0 ? { minor, error: null } : { minor: null, error: "Enter an amount above zero" };
  } catch {
    return { minor: null, error: `Not a valid ${currency} amount` };
  }
}

function FormDialog({
  open,
  onOpenChange,
  title,
  onSubmit,
  submitLabel,
  disabled,
  children,
}: {
  open: boolean;
  onOpenChange: (o: boolean) => void;
  title: string;
  onSubmit: () => void;
  submitLabel: string;
  disabled: boolean;
  children: ReactNode;
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="bg-surface sm:max-w-md">
        <DialogHeader>
          <DialogTitle className="text-headline">{title}</DialogTitle>
        </DialogHeader>
        <form
          className="space-y-3"
          onSubmit={(e) => {
            e.preventDefault();
            if (!disabled) onSubmit();
          }}
        >
          {children}
          <DialogFooter className="pt-2">
            <Button type="submit" size="sm" disabled={disabled}>
              {submitLabel}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

// --- account ----------------------------------------------------------------

export function AccountDialog({
  open,
  onOpenChange,
  onCreated,
}: {
  open: boolean;
  onOpenChange: (o: boolean) => void;
  onCreated?: (a: Account) => void;
}) {
  const { user } = useAuth();
  const [name, setName] = useState("");
  const [kind, setKind] = useState<AccountKind>("bank");
  const [currency, setCurrency] = useState(user?.base_currency ?? "IDR");
  const [opening, setOpening] = useState("");
  const cur = currency.toUpperCase();
  const parsed = parseAmount(/^[A-Z]{3}$/.test(cur) ? cur : "XXX", opening);

  const create = useMoneyMutation(authedApi.createAccount, {
    onSuccess: (a) => {
      onOpenChange(false);
      setName("");
      setOpening("");
      onCreated?.(a);
    },
  });

  const currencyError = /^[A-Z]{3}$/.test(cur) ? null : "Three-letter code, e.g. IDR, USD";
  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title="New account"
      submitLabel="Create account"
      disabled={!name.trim() || !!currencyError || !!parsed.error || create.isPending}
      onSubmit={() => {
        const minor = parsed.minor ?? 0;
        create.mutate({
          name,
          kind,
          currency: cur,
          // What you owe is stored negative, so net worth just sums.
          opening_balance_minor: isLiability(kind) ? -minor : minor,
        });
      }}
    >
      <Field label="Name" value={name} onChange={(e) => setName(e.target.value)} placeholder="BCA, GoPay, Wallet…" autoFocus />
      <div className="grid grid-cols-2 gap-3">
        <SelectField label="Type" value={kind} onChange={(e) => setKind(e.target.value as AccountKind)}>
          {KINDS.map((k) => (
            <option key={k} value={k}>
              {KIND_LABEL[k]}
            </option>
          ))}
        </SelectField>
        <Field
          label="Currency"
          value={currency}
          maxLength={3}
          onChange={(e) => setCurrency(e.target.value.toUpperCase())}
          error={currency.length === 3 ? currencyError : null}
          className="font-mono"
        />
      </div>
      <Field
        label={isLiability(kind) ? "Currently owed" : "Current balance"}
        inputMode="decimal"
        value={opening}
        onChange={(e) => setOpening(e.target.value)}
        placeholder="0"
        error={parsed.error}
        hint="What it holds today. Transactions add to this."
      />
    </FormDialog>
  );
}

// --- transaction / transfer -------------------------------------------------

type Mode = "expense" | "income" | "transfer";
const MODES = [
  { value: "expense" as const, label: "Expense" },
  { value: "income" as const, label: "Income" },
  { value: "transfer" as const, label: "Transfer" },
];

export function TransactionDialog({
  open,
  onOpenChange,
  accountId,
}: {
  open: boolean;
  onOpenChange: (o: boolean) => void;
  accountId?: string;
}) {
  const accounts = (useAccounts().data ?? []).filter((a) => !a.archived);
  const categories = useCategories().data ?? [];
  const [mode, setMode] = useState<Mode>("expense");
  const [fromId, setFromId] = useState("");
  const [toId, setToId] = useState("");
  const [amount, setAmount] = useState("");
  const [toAmount, setToAmount] = useState("");
  const [date, setDate] = useState(today);
  const [categoryId, setCategoryId] = useState("");
  const [note, setNote] = useState("");

  // Fall back to the first account so the form is usable without a click.
  const from = accounts.find((a) => a.id === (fromId || accountId)) ?? accounts[0];
  const to = accounts.find((a) => a.id === toId && a.id !== from?.id);
  const crossCurrency = mode === "transfer" && !!from && !!to && from.currency !== to.currency;
  const amt = parseAmount(from?.currency ?? "IDR", amount);
  const toAmt = parseAmount(to?.currency ?? "IDR", toAmount);

  const reset = () => {
    onOpenChange(false);
    setAmount("");
    setToAmount("");
    setNote("");
    setCategoryId("");
    setFromId("");
  };
  const createTx = useMoneyMutation(authedApi.createTransaction, { onSuccess: reset });
  const createTransfer = useMoneyMutation(authedApi.createTransfer, { onSuccess: reset });
  const pending = createTx.isPending || createTransfer.isPending;

  const invalid =
    !from ||
    amt.minor === null ||
    !date ||
    (mode === "transfer" && (!to || (crossCurrency && toAmt.minor === null)));

  function submit() {
    if (!from || amt.minor === null) return;
    const n = note.trim() || undefined;
    if (mode === "transfer") {
      if (!to) return;
      createTransfer.mutate({
        from_account_id: from.id,
        to_account_id: to.id,
        date,
        amount_minor: amt.minor,
        to_amount_minor: crossCurrency ? (toAmt.minor ?? undefined) : undefined,
        note: n,
      });
      return;
    }
    createTx.mutate({
      account_id: from.id,
      date,
      amount_minor: mode === "expense" ? -amt.minor : amt.minor,
      category_id: categoryId || undefined,
      note: n,
    });
  }

  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title="New transaction"
      submitLabel="Save"
      disabled={invalid || pending}
      onSubmit={submit}
    >
      <SegmentedControl name="tx-mode" label="Type" value={mode} options={MODES} onChange={setMode} className="w-full [&>label]:flex-1" />
      <div className={cn("grid gap-3", mode === "transfer" && "grid-cols-2")}>
        <SelectField label={mode === "transfer" ? "From" : "Account"} value={from?.id ?? ""} onChange={(e) => setFromId(e.target.value)}>
          {accounts.map((a) => (
            <option key={a.id} value={a.id}>
              {a.name} · {a.currency}
            </option>
          ))}
        </SelectField>
        {mode === "transfer" ? (
          <SelectField label="To" value={to?.id ?? ""} onChange={(e) => setToId(e.target.value)}>
            <option value="" disabled>
              Choose…
            </option>
            {accounts
              .filter((a) => a.id !== from?.id)
              .map((a) => (
                <option key={a.id} value={a.id}>
                  {a.name} · {a.currency}
                </option>
              ))}
          </SelectField>
        ) : null}
      </div>
      <div className={cn("grid gap-3", crossCurrency ? "grid-cols-2" : "grid-cols-[1fr_auto]")}>
        <Field
          label={`Amount${from ? ` (${from.currency})` : ""}`}
          inputMode="decimal"
          value={amount}
          onChange={(e) => setAmount(e.target.value)}
          error={amt.error}
          autoFocus
          className="font-mono"
        />
        {crossCurrency ? (
          <Field
            label={`Arrived (${to?.currency})`}
            inputMode="decimal"
            value={toAmount}
            onChange={(e) => setToAmount(e.target.value)}
            error={toAmt.error}
            className="font-mono"
          />
        ) : (
          <Field label="Date" type="date" value={date} onChange={(e) => setDate(e.target.value)} />
        )}
      </div>
      {crossCurrency ? <Field label="Date" type="date" value={date} onChange={(e) => setDate(e.target.value)} /> : null}
      {mode !== "transfer" ? (
        <SelectField label="Category" value={categoryId} onChange={(e) => setCategoryId(e.target.value)}>
          <option value="">None</option>
          {categories
            .filter((c) => c.kind === mode)
            .map((c) => (
              <option key={c.id} value={c.id}>
                {c.name}
              </option>
            ))}
        </SelectField>
      ) : null}
      <Field label="Note" value={note} onChange={(e) => setNote(e.target.value)} placeholder="Optional" />
    </FormDialog>
  );
}
