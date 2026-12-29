import { useMutation } from "@tanstack/react-query";
import { useState } from "react";
import { toast } from "sonner";

import { Amount } from "@/components/money";
import { SelectField } from "@/components/money-forms";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { authedApi, type Account, type TradeImportMapping, type TradeImportPreview } from "@/lib/api";
import { errorMessage, useInstruments, useMoneyMutation } from "@/lib/money";
import { setPref, usePrefs } from "@/lib/prefs";

const MAX_BYTES = 1 << 20;
const tradesLabel = (n: number) => `${n} ${n === 1 ? "trade" : "trades"}`;

type Col = "date_col" | "symbol_col" | "side_col" | "qty_col" | "price_col" | "fee_col";

/**
 * Broker trade CSV → preview → commit, the twin of ImportDialog. Symbols are
 * matched to instruments the user already has; unknown ones are flagged, not
 * created. ponytail: a second dialog rather than a generic one, since the
 * mapping, table and commit body all differ; merge them if a third shows up.
 */
export function TradeImportDialog({ open, onOpenChange, account }: { open: boolean; onOpenChange: (o: boolean) => void; account: Account }) {
  const { tradeImportMappings } = usePrefs();
  const { data: instruments = [] } = useInstruments();
  const [csv, setCsv] = useState("");
  const [preview, setPreview] = useState<TradeImportPreview | null>(null);
  const [skip, setSkip] = useState<Set<number>>(new Set());
  const [moveCash, setMoveCash] = useState(true);

  const parse = useMutation({
    mutationFn: authedApi.previewTradeImport,
    onSuccess: (p) => {
      setPreview(p);
      setSkip(new Set(p.rows.filter((r) => r.duplicate || r.error).map((r) => r.line)));
    },
    onError: (e) => toast.error(errorMessage(e)),
  });
  const commit = useMoneyMutation(authedApi.commitTradeImport, {
    onSuccess: (res) => {
      if (preview) setPref("tradeImportMappings", { ...tradeImportMappings, [account.id]: preview.mapping });
      toast.success(`Imported ${tradesLabel(res.created)}${res.skipped ? `, ${res.skipped} already there` : ""}`);
      close(false);
    },
  });

  const close = (o: boolean) => {
    if (!o) {
      setCsv("");
      setPreview(null);
    }
    onOpenChange(o);
  };
  const remap = (patch: Partial<TradeImportMapping>) => {
    if (preview) parse.mutate({ id: account.id, csv, mapping: { ...preview.mapping, ...patch } });
  };

  const rows = preview?.rows ?? [];
  const picked = rows.filter((r) => !skip.has(r.line) && !r.error);
  const m = preview?.mapping;
  const currencyOf = (id?: string) => instruments.find((i) => i.id === id)?.currency ?? account.currency;
  // The cash leg is booked in the account's currency, like the single trade form.
  const cashOk = picked.every((r) => currencyOf(r.instrument_id) === account.currency);
  const colSelect = (label: string, key: Col, optional = false) => (
    <SelectField
      label={label}
      value={m?.[key] ?? ""}
      onChange={(e) => remap({ [key]: e.target.value === "" ? undefined : Number(e.target.value) })}
    >
      {optional ? <option value="">None</option> : null}
      {(preview?.header ?? []).map((h, i) => (
        <option key={i} value={i}>
          {i + 1}. {h || "(blank)"}
        </option>
      ))}
    </SelectField>
  );

  return (
    <Dialog open={open} onOpenChange={close}>
      <DialogContent className="bg-surface sm:max-w-4xl">
        <DialogHeader>
          <DialogTitle className="text-headline">Import trades into {account.name}</DialogTitle>
        </DialogHeader>
        {!preview ? (
          <div className="space-y-2">
            <label className="text-label text-ink block" htmlFor="trade-import-file">
              Broker trade history (.csv)
            </label>
            <input
              id="trade-import-file"
              type="file"
              accept=".csv,text/csv"
              className="text-sm"
              onChange={async (e) => {
                const file = e.target.files?.[0];
                if (!file) return;
                if (file.size > MAX_BYTES) return toast.error("That file is over 1 MB. Export a shorter date range.");
                const text = await file.text();
                setCsv(text);
                parse.mutate({ id: account.id, csv: text, mapping: tradeImportMappings?.[account.id] });
              }}
            />
            <p className="text-caption text-dim">
              Export the trade history from your broker. Symbols must already be under Holdings; columns are guessed and you
              can fix them before anything is saved.
            </p>
          </div>
        ) : (
          <div className="space-y-3">
            <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
              <SelectField label="Header is line" value={m!.skip_rows} onChange={(e) => remap({ skip_rows: Number(e.target.value) })}>
                <option value={0}>No header</option>
                {Array.from({ length: 15 }, (_, i) => (
                  <option key={i} value={i + 1}>
                    {i + 1}
                  </option>
                ))}
              </SelectField>
              {colSelect("Date", "date_col")}
              <SelectField
                label="Date order"
                value={m!.date_order}
                onChange={(e) => remap({ date_order: e.target.value as TradeImportMapping["date_order"] })}
              >
                <option value="DMY">Day/Month/Year</option>
                <option value="MDY">Month/Day/Year</option>
                <option value="YMD">Year-Month-Day</option>
              </SelectField>
              {colSelect("Symbol", "symbol_col")}
              {colSelect("Buy/sell", "side_col")}
              {colSelect("Quantity", "qty_col")}
              <SelectField
                label="Quantity in"
                value={m!.qty_unit}
                onChange={(e) => remap({ qty_unit: e.target.value as TradeImportMapping["qty_unit"] })}
              >
                <option value="shares">Shares / units</option>
                <option value="lots">Lots (100 shares)</option>
              </SelectField>
              {colSelect("Price", "price_col")}
              {colSelect("Fee", "fee_col", true)}
              <SelectField
                label="Number format"
                value={m!.decimal}
                onChange={(e) => remap({ decimal: e.target.value as TradeImportMapping["decimal"] })}
              >
                <option value=",">1.250.000,00</option>
                <option value=".">1,250,000.00</option>
              </SelectField>
            </div>

            <div className="flex items-center gap-2">
              <label className="text-label text-ink flex items-center gap-2">
                <input type="checkbox" checked={moveCash && cashOk} disabled={!cashOk} onChange={(e) => setMoveCash(e.target.checked)} />
                Move the cash in {account.name}
              </label>
              {cashOk ? null : <span className="text-caption text-dim">Some trades aren't in {account.currency}.</span>}
              <span className="text-caption text-dim ml-auto">
                {picked.length} of {rows.length} rows ticked
              </span>
            </div>

            <div className="border-border max-h-[45vh] overflow-auto rounded-md border">
              <table className="w-full text-sm">
                <thead className="bg-surface sticky top-0 text-left">
                  <tr className="text-caption text-dim">
                    <th className="w-8 p-2">
                      <input
                        type="checkbox"
                        aria-label="Tick all rows"
                        checked={picked.length > 0 && picked.length === rows.filter((r) => !r.error).length}
                        onChange={(e) =>
                          setSkip(new Set(e.target.checked ? rows.filter((r) => r.error).map((r) => r.line) : rows.map((r) => r.line)))
                        }
                      />
                    </th>
                    <th className="p-2">Date</th>
                    <th className="p-2">Symbol</th>
                    <th className="p-2">Side</th>
                    <th className="p-2 text-right">Quantity</th>
                    <th className="p-2 text-right">Price</th>
                    <th className="p-2 text-right">Fee</th>
                  </tr>
                </thead>
                <tbody>
                  {rows.map((r) => (
                    <tr key={r.line} className={r.error || skip.has(r.line) ? "text-dim" : ""}>
                      <td className="p-2">
                        <input
                          type="checkbox"
                          aria-label={`Import line ${r.line}`}
                          disabled={!!r.error}
                          checked={!r.error && !skip.has(r.line)}
                          onChange={(e) => {
                            const next = new Set(skip);
                            if (e.target.checked) next.delete(r.line);
                            else next.add(r.line);
                            setSkip(next);
                          }}
                        />
                      </td>
                      <td className="p-2 font-mono whitespace-nowrap">{r.date ?? "—"}</td>
                      <td className="p-2">
                        {r.symbol}
                        {r.duplicate ? <span className="text-caption text-dim ml-2">already imported</span> : null}
                        {r.error ? <span className="text-caption text-negative ml-2">line {r.line}: {r.error}</span> : null}
                      </td>
                      <td className="p-2">{r.side ?? ""}</td>
                      <td className="p-2 text-right font-mono">{r.qty ?? ""}</td>
                      <td className="p-2 text-right font-mono">{r.price ?? ""}</td>
                      <td className="p-2 text-right">
                        {r.fee_minor ? <Amount currency={currencyOf(r.instrument_id)} minor={r.fee_minor} size="sm" /> : null}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </div>
        )}
        <DialogFooter>
          {preview ? (
            <Button type="button" size="sm" variant="ghost" onClick={() => setPreview(null)}>
              Another file
            </Button>
          ) : null}
          <Button
            type="button"
            size="sm"
            disabled={!picked.length || commit.isPending || parse.isPending}
            onClick={() =>
              commit.mutate({
                id: account.id,
                move_cash: moveCash && cashOk,
                rows: picked.map((r) => ({
                  instrument_id: r.instrument_id!,
                  date: r.date!,
                  side: r.side!,
                  qty: r.qty!,
                  price: r.price!,
                  fee_minor: r.fee_minor,
                  import_key: r.import_key,
                })),
              })
            }
          >
            {parse.isPending ? "Reading…" : `Import ${tradesLabel(picked.length)}`}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
