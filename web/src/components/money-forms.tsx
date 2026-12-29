import { toMinor } from "@financially/domain/money";
import { useId, useState, type ReactNode } from "react";

import { Field } from "@/components/field";
import { decimalsFor, formatMoney, formatValue, useHidden } from "@/components/money";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { SegmentedControl } from "@/components/ui/segmented-control";
import { authedApi, type Account, type AccountKind, type Exchange, type Instrument } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import {
  EXCHANGE_LABEL,
  KIND_LABEL,
  KINDS,
  isLiability,
  today,
  useAccounts,
  useCategories,
  useInstruments,
  useMoneyMutation,
} from "@/lib/money";
import { LOT, setPref, usePrefs } from "@/lib/prefs";
import { cn } from "@/lib/utils";

// ponytail: native <select> instead of the radix Select; it is keyboard- and
// screen-reader-correct for free and these lists are short.
const selectClass =
  "border-input dark:bg-input/30 h-9 w-full rounded-md border bg-transparent px-2 text-sm outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50";

export function SelectField({ label, children, ...props }: React.ComponentProps<"select"> & { label: string }) {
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
  // null = not picked yet, so the last category used for this type is offered.
  const [pickedCategory, setCategoryId] = useState<string | null>(null);
  const [note, setNote] = useState("");
  const { lastAccountId, lastCategory } = usePrefs();

  // The account in view wins, then the last one used, then the first, so the form is usable without a click.
  const from =
    accounts.find((a) => a.id === (fromId || accountId)) ?? accounts.find((a) => a.id === lastAccountId) ?? accounts[0];
  const remembered = mode === "transfer" ? undefined : lastCategory?.[mode];
  const categoryId =
    pickedCategory ?? (categories.some((c) => c.id === remembered && c.kind === mode) ? remembered! : "");
  const to = accounts.find((a) => a.id === toId && a.id !== from?.id);
  const crossCurrency = mode === "transfer" && !!from && !!to && from.currency !== to.currency;
  const amt = parseAmount(from?.currency ?? "IDR", amount);
  const toAmt = parseAmount(to?.currency ?? "IDR", toAmount);

  const reset = () => {
    onOpenChange(false);
    setAmount("");
    setToAmount("");
    setNote("");
    setCategoryId(null);
    setFromId("");
  };
  const createTx = useMoneyMutation(authedApi.createTransaction, {
    onSuccess: (tx) => {
      setPref("lastAccountId", tx.account_id);
      if (mode !== "transfer") setPref("lastCategory", { ...lastCategory, [mode]: tx.category_id ?? "" });
      reset();
    },
  });
  const createTransfer = useMoneyMutation(authedApi.createTransfer, {
    onSuccess: () => {
      if (from) setPref("lastAccountId", from.id);
      reset();
    },
  });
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
      <SegmentedControl
        name="tx-mode"
        label="Type"
        value={mode}
        options={MODES}
        onChange={(m) => {
          setMode(m);
          setCategoryId(null);
        }} className="w-full [&>label]:flex-1" />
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

// --- balance update ---------------------------------------------------------

/**
 * Type what the bank app shows; one uncategorised "Balance update" row closes the gap,
 * so a month of untracked spending costs one number instead of dozens of entries.
 */
export function BalanceDialog({ open, onOpenChange, account }: { open: boolean; onOpenChange: (o: boolean) => void; account: Account }) {
  const [raw, setRaw] = useState("");
  const hidden = useHidden();
  const liability = isLiability(account.kind);
  let typed: number | null = null;
  let error: string | null = null;
  if (raw.trim()) {
    try {
      typed = toMinor(account.currency, raw.replace(/[,_ ]/g, ""));
    } catch {
      error = `Not a valid ${account.currency} amount`;
    }
  }
  // What you owe is stored negative, same as the account form.
  const target = typed === null ? null : liability ? -typed : typed;
  const diff = target === null ? 0 : target - account.balance_minor;
  const create = useMoneyMutation(authedApi.createTransaction, {
    onSuccess: () => {
      onOpenChange(false);
      setRaw("");
    },
  });

  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title={`Update ${account.name} balance`}
      submitLabel="Update balance"
      disabled={target === null || diff === 0 || create.isPending}
      onSubmit={() => create.mutate({ account_id: account.id, date: today(), amount_minor: diff, note: "Balance update" })}
    >
      <Field
        label={liability ? "Currently owed" : "Balance in your bank app"}
        inputMode="decimal"
        value={raw}
        onChange={(e) => setRaw(e.target.value)}
        error={error}
        autoFocus
        className="font-mono"
        hint={
          target === null
            ? `Now ${formatMoney(account.currency, account.balance_minor, hidden)}.`
            : diff === 0
              ? "Already matches."
              : `Adds one ${diff > 0 ? "+" : ""}${formatMoney(account.currency, diff, hidden)} "Balance update" with no category.`
        }
      />
    </FormDialog>
  );
}

// --- trade ------------------------------------------------------------------

/** "1,250.5" → "1250.5"; null when it is not a positive decimal. */
function parseDecimal(raw: string): string | null {
  const v = raw.replace(/[,_ ]/g, "");
  return /^\d+(\.\d+)?$/.test(v) && Number(v) > 0 ? v : null;
}

const NEW = "__new";
const SIDES = [
  { value: "buy" as const, label: "Buy" },
  { value: "sell" as const, label: "Sell" },
];

/**
 * Record a buy or sell. The instrument list ends in "Add new…", which looks
 * the ticker up at the price source (or makes a manual one) before the trade
 * is saved, so adding a first holding is one form.
 */
export function TradeDialog({
  open,
  onOpenChange,
  instrumentId,
}: {
  open: boolean;
  onOpenChange: (o: boolean) => void;
  instrumentId?: string;
}) {
  const accounts = (useAccounts().data ?? []).filter((a) => !a.archived);
  const instruments = useInstruments().data ?? [];
  const [side, setSide] = useState<"buy" | "sell">("buy");
  const [pick, setPick] = useState(instrumentId ?? "");
  const [exchange, setExchange] = useState<Exchange>("IDX");
  const [symbol, setSymbol] = useState("");
  const [name, setName] = useState("");
  const [currency, setCurrency] = useState("IDR");
  const [coupon, setCoupon] = useState("");
  const [maturity, setMaturity] = useState("");
  const [freq, setFreq] = useState<1 | 2 | 4 | 12>(12);
  const [accountId, setAccountId] = useState("");
  const [date, setDate] = useState(today);
  const [qty, setQty] = useState("");
  const [price, setPrice] = useState("");
  const [fee, setFee] = useState("");
  const [note, setNote] = useState("");
  const [moveCash, setMoveCash] = useState(true);

  const adding = pick === NEW || instruments.length === 0;
  const inst = adding ? undefined : (instruments.find((i) => i.id === pick) ?? instruments[0]);
  const bond = inst ? inst.exchange === "SBN" : exchange === "SBN";
  const cur = inst?.currency ?? (exchange === "MANUAL" ? currency.toUpperCase() : exchange === "US" || exchange === "CRYPTO" ? "USD" : "IDR");
  // Brokerage and wallet accounts first: that's where positions usually sit.
  const sorted = [...accounts].sort(
    (a, b) => Number(!["brokerage", "crypto_wallet"].includes(a.kind)) - Number(!["brokerage", "crypto_wallet"].includes(b.kind)),
  );
  const account = sorted.find((a) => a.id === accountId) ?? sorted[0];
  // The cash leg is booked in the account's currency, so it needs to match.
  const cashOk = account?.currency === cur;
  const lots = usePrefs().idxUnit === "lots" && (inst?.exchange ?? exchange) === "IDX";
  const q = parseDecimal(qty);
  // Stored in shares; in lots mode the box takes lots of 100.
  const shares = q && lots ? String(Number(q) * LOT) : q;
  // A bond's price is per 1 IDR of face value; blank means bought at par.
  const p = bond && !price.trim() ? "1" : price.trim() === "0" ? "0" : parseDecimal(price);
  const rate = parseDecimal(coupon) ?? (coupon.trim() === "0" ? "0" : null);
  const f = fee.trim() ? parseAmount(cur, fee) : { minor: 0, error: null };

  const reset = () => {
    onOpenChange(false);
    setQty("");
    setPrice("");
    setFee("");
    setNote("");
    setSymbol("");
    setName("");
    if (pick === NEW) setPick("");
  };
  const save = useMoneyMutation(
    async () => {
      let target: Instrument | undefined = inst;
      if (!target) {
        const manual = exchange === "MANUAL";
        target = await authedApi.createInstrument({
          exchange,
          symbol: symbol.trim(),
          name: manual || bond ? name.trim() || undefined : undefined,
          currency: manual ? currency.trim() : undefined,
          ...(bond ? { coupon_rate: rate!, maturity, coupon_freq: freq } : {}),
        });
        setPick(target.id); // a failed trade below keeps the new instrument picked
      }
      return authedApi.createTrade({
        account_id: account!.id,
        instrument_id: target.id,
        date,
        side,
        qty: shares!,
        price: p!,
        fee_minor: f.minor ?? 0,
        note: note.trim() || undefined,
        move_cash: moveCash && cashOk,
      });
    },
    { onSuccess: reset },
  );

  const invalid =
    !account ||
    !q ||
    !p ||
    f.minor === null ||
    !date ||
    (adding &&
      (!symbol.trim() ||
        (exchange === "MANUAL" && (!name.trim() || !/^[a-z]{3}$/i.test(currency.trim()))) ||
        (exchange === "SBN" && (rate === null || !maturity))));
  const total = shares && p ? Number(shares) * Number(p) : null;
  const feeMajor = (f.minor ?? 0) / 10 ** decimalsFor(cur);
  const cash = total === null ? null : side === "buy" ? -(total + feeMajor) : total - feeMajor;

  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title="New trade"
      submitLabel="Save"
      disabled={invalid || save.isPending}
      onSubmit={() => save.mutate(undefined)}
    >
      <SegmentedControl name="trade-side" label="Side" value={side} options={SIDES} onChange={setSide} className="w-full [&>label]:flex-1" />
      <SelectField label="Instrument" value={adding ? NEW : (inst?.id ?? "")} onChange={(e) => setPick(e.target.value)}>
        {instruments.map((i) => (
          <option key={i.id} value={i.id}>
            {i.symbol} · {i.name}
          </option>
        ))}
        <option value={NEW}>Add new…</option>
      </SelectField>
      {adding ? (
        <div className="border-outline space-y-3 rounded-md border p-3">
          <div className="grid grid-cols-2 gap-3">
            <SelectField label="Market" value={exchange} onChange={(e) => setExchange(e.target.value as Exchange)}>
              {(Object.keys(EXCHANGE_LABEL) as Exchange[]).map((x) => (
                <option key={x} value={x}>
                  {EXCHANGE_LABEL[x]}
                </option>
              ))}
            </SelectField>
            <Field
              label="Symbol"
              value={symbol}
              onChange={(e) => setSymbol(e.target.value)}
              placeholder={{ IDX: "BBCA", US: "AAPL", CRYPTO: "BTC", MANUAL: "SUCOR-MM", SBN: "ORI025" }[exchange]}
              autoFocus
              className="font-mono"
            />
          </div>
          {exchange === "SBN" ? (
            <div className="grid grid-cols-3 gap-3">
              <Field label="Coupon % a year" inputMode="decimal" value={coupon} onChange={(e) => setCoupon(e.target.value)} placeholder="6.25" className="font-mono" />
              <Field label="Maturity" type="date" value={maturity} onChange={(e) => setMaturity(e.target.value)} />
              <SelectField label="Coupons" value={freq} onChange={(e) => setFreq(Number(e.target.value) as 1 | 2 | 4 | 12)}>
                <option value={12}>Monthly</option>
                <option value={4}>Quarterly</option>
                <option value={2}>Twice a year</option>
                <option value={1}>Yearly</option>
              </SelectField>
            </div>
          ) : exchange === "MANUAL" ? (
            <div className="grid grid-cols-[1fr_6rem] gap-3">
              <Field label="Name" value={name} onChange={(e) => setName(e.target.value)} placeholder="Sucorinvest Money Market" />
              <Field label="Currency" value={currency} onChange={(e) => setCurrency(e.target.value)} maxLength={3} className="font-mono" />
            </div>
          ) : (
            <p className="text-caption text-faint">Name, currency and today's price are looked up when you save.</p>
          )}
        </div>
      ) : null}
      <div className="grid grid-cols-2 gap-3">
        <SelectField label="Account" value={account?.id ?? ""} onChange={(e) => setAccountId(e.target.value)}>
          {sorted.map((a) => (
            <option key={a.id} value={a.id}>
              {a.name}
            </option>
          ))}
        </SelectField>
        <Field label="Date" type="date" value={date} onChange={(e) => setDate(e.target.value)} />
      </div>
      <div className="grid grid-cols-3 gap-3">
        <Field
          label={bond ? "Face value (IDR)" : lots ? "Lots" : "Quantity"}
          inputMode="decimal"
          value={qty}
          onChange={(e) => setQty(e.target.value)}
          className="font-mono"
          hint={bond ? undefined : lots ? `1 lot = ${LOT} shares` : (inst?.exchange ?? exchange) === "IDX" ? "Shares (lots: see Settings)" : undefined}
        />
        <Field
          label={bond ? "Price per 1 IDR" : `Price (${cur})`}
          inputMode="decimal"
          value={price}
          onChange={(e) => setPrice(e.target.value)}
          placeholder={bond ? "1" : undefined}
          className="font-mono"
        />
        <Field label="Fee" inputMode="decimal" value={fee} onChange={(e) => setFee(e.target.value)} error={f.error} placeholder="0" className="font-mono" />
      </div>
      <label className="text-label text-ink flex items-start gap-2">
        <input
          type="checkbox"
          checked={moveCash && cashOk}
          disabled={!cashOk}
          onChange={(e) => setMoveCash(e.target.checked)}
          className="accent-primary mt-0.5 size-4"
        />
        <span>
          {side === "buy" ? "Take the cost out of" : "Put the proceeds into"} {account?.name ?? "the account"}
          {cash !== null ? <span className="text-caption text-dim block font-mono">{formatValue(cur, cash, { signed: true })}</span> : null}
          {cashOk ? null : (
            <span className="text-caption text-faint block">
              {account?.name} is in {account?.currency}, this is in {cur}. Record the transfer yourself.
            </span>
          )}
        </span>
      </label>
      <Field label="Note" value={note} onChange={(e) => setNote(e.target.value)} placeholder="Optional" />
    </FormDialog>
  );
}
