import { useMutation } from "@tanstack/react-query";
import { useState } from "react";
import { toast } from "sonner";

import { Amount } from "@/components/money";
import { SelectField } from "@/components/money-forms";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { authedApi, type Account, type ImportMapping, type ImportPreview } from "@/lib/api";
import { errorMessage, useCategories, useMoneyMutation } from "@/lib/money";
import { setPref, usePrefs } from "@/lib/prefs";

const MAX_BYTES = 1 << 20;
// The longest side Claude reads at full detail; bigger only costs more.
const MAX_SIDE = 1568;

/** Downscaled JPEG, base64 without the data: prefix. */
async function pictureBase64(file: File): Promise<string> {
  const img = await createImageBitmap(file);
  const scale = Math.min(1, MAX_SIDE / Math.max(img.width, img.height));
  const canvas = document.createElement("canvas");
  canvas.width = Math.round(img.width * scale);
  canvas.height = Math.round(img.height * scale);
  canvas.getContext("2d")!.drawImage(img, 0, 0, canvas.width, canvas.height);
  return canvas.toDataURL("image/jpeg", 0.85).split(",")[1];
}

/** A CSV preview, or picture drafts (no mapping to fix). */
type Review = { mapping?: ImportMapping; header?: string[]; rows: ImportPreview["rows"] };
const rowsLabel = (n: number) => `${n} ${n === 1 ? "row" : "rows"}`;

type Col = "amount_col" | "sign_col" | "debit_col" | "credit_col";

/**
 * Bank CSV or a picture → preview → commit. The server parses and flags duplicates; this
 * dialog only lets the user fix the column mapping, untick rows and set
 * categories. Nothing is saved until "Import".
 */
export function ImportDialog({ open, onOpenChange, account }: { open: boolean; onOpenChange: (o: boolean) => void; account: Account }) {
  const { importMappings } = usePrefs();
  const { data: categories = [] } = useCategories();
  const [csv, setCsv] = useState("");
  const [preview, setPreview] = useState<Review | null>(null);
  const [skip, setSkip] = useState<Set<number>>(new Set());
  const [cats, setCats] = useState<Record<number, string>>({});
  const [bulk, setBulk] = useState("");
  const [email, setEmail] = useState("");

  const review = (p: Review) => {
    setPreview(p);
    // Duplicates and broken rows start unticked; everything else is in.
    setSkip(new Set(p.rows.filter((r) => r.duplicate || r.error).map((r) => r.line)));
    // A picture's suggested categories start filled in.
    setCats(Object.fromEntries(p.rows.filter((r) => r.category_id).map((r) => [r.line, r.category_id!])));
  };
  const parse = useMutation({ mutationFn: authedApi.previewImport, onSuccess: review, onError: (e) => toast.error(errorMessage(e)) });
  const scan = useMutation({
    // A File is a picture; a string is email text or a whole .eml.
    mutationFn: async (input: File | string) =>
      authedApi.scan(typeof input === "string" ? { id: account.id, text: input } : { id: account.id, image: await pictureBase64(input) }),
    onSuccess: review,
    onError: (e) => toast.error(e instanceof DOMException ? "Can't open that picture. Try a JPEG or PNG." : errorMessage(e)),
  });
  const commit = useMoneyMutation(authedApi.commitImport, {
    onSuccess: (res) => {
      if (preview?.mapping) setPref("importMappings", { ...importMappings, [account.id]: preview.mapping });
      toast.success(`Imported ${rowsLabel(res.created)}${res.skipped ? `, ${res.skipped} already there` : ""}`);
      close(false);
    },
  });

  const close = (o: boolean) => {
    if (!o) {
      setCsv("");
      setPreview(null);
      setCats({});
      setBulk("");
      setEmail("");
    }
    onOpenChange(o);
  };

  const remap = (patch: Partial<ImportMapping>) => {
    if (preview?.mapping) parse.mutate({ id: account.id, csv, mapping: { ...preview.mapping, ...patch } });
  };

  const rows = preview?.rows ?? [];
  const picked = rows.filter((r) => !skip.has(r.line) && !r.error);
  const m = preview?.mapping;
  const split = m?.amount_col === undefined;
  const colOptions = (preview?.header ?? []).map((h, i) => (
    <option key={i} value={i}>
      {i + 1}. {h || "(blank)"}
    </option>
  ));
  const colSelect = (label: string, key: Col | "date_col" | "description_col", optional = false) => (
    <SelectField
      label={label}
      value={m?.[key] ?? ""}
      onChange={(e) => remap({ [key]: e.target.value === "" ? undefined : Number(e.target.value) })}
    >
      {optional ? <option value="">None</option> : null}
      {colOptions}
    </SelectField>
  );

  const kindOf = (minor: number) => (minor < 0 ? "expense" : "income");
  const applyBulk = () => {
    const cat = categories.find((c) => c.id === bulk);
    if (!cat) return;
    const next = { ...cats };
    // A category only fits rows going its way: Food on spending, Salary on income.
    for (const r of picked) if (kindOf(r.amount_minor!) === cat.kind) next[r.line] = cat.id;
    setCats(next);
  };

  return (
    <Dialog open={open} onOpenChange={close}>
      <DialogContent className="bg-surface sm:max-w-4xl">
        <DialogHeader>
          <DialogTitle className="text-headline">Import into {account.name}</DialogTitle>
        </DialogHeader>
        {!preview ? (
          <div className="space-y-2">
            <label className="text-label text-ink block" htmlFor="import-file">
              Bank statement (.csv)
            </label>
            <input
              id="import-file"
              type="file"
              accept=".csv,text/csv"
              className="text-sm"
              onChange={async (e) => {
                const file = e.target.files?.[0];
                if (!file) return;
                if (file.size > MAX_BYTES) return toast.error("That file is over 1 MB. Export a shorter date range.");
                const text = await file.text();
                setCsv(text);
                parse.mutate({ id: account.id, csv: text, mapping: importMappings?.[account.id] });
              }}
            />
            <p className="text-caption text-dim">
              Export from internet banking. Columns are guessed and you can fix them before anything is saved.
            </p>
            <label className="text-label text-ink block pt-2" htmlFor="scan-file">
              Or a picture: a receipt or a transfer screenshot
            </label>
            <input
              id="scan-file"
              type="file"
              accept="image/*"
              className="text-sm"
              disabled={scan.isPending}
              onChange={(e) => {
                const file = e.target.files?.[0];
                if (file) scan.mutate(file);
              }}
            />
            <p className="text-caption text-dim">
              {scan.isPending ? "Reading…" : "It's read into rows to check here; the picture isn't kept."}
            </p>
            <label className="text-label text-ink block pt-2" htmlFor="scan-email">
              Or an email: paste it, or upload the .eml
            </label>
            <textarea
              id="scan-email"
              rows={4}
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              placeholder="Paste a bank, e-wallet or shop email"
              className="border-border bg-surface w-full rounded-md border p-2 text-sm"
            />
            <div className="flex items-center gap-2">
              <Button type="button" size="sm" variant="outline" disabled={!email.trim() || scan.isPending} onClick={() => scan.mutate(email)}>
                Read email
              </Button>
              <input
                id="scan-eml"
                type="file"
                accept=".eml,message/rfc822"
                aria-label="Upload a .eml file"
                className="text-sm"
                disabled={scan.isPending}
                onChange={async (e) => {
                  const file = e.target.files?.[0];
                  if (!file) return;
                  if (file.size > MAX_BYTES) return toast.error("That email is over 1 MB.");
                  scan.mutate(await file.text());
                }}
              />
            </div>
          </div>
        ) : (
          <div className="space-y-3">
            {m ? (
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
                  onChange={(e) => remap({ date_order: e.target.value as ImportMapping["date_order"] })}
                >
                  <option value="DMY">Day/Month/Year</option>
                  <option value="MDY">Month/Day/Year</option>
                  <option value="YMD">Year-Month-Day</option>
                </SelectField>
                {colSelect("Description", "description_col")}
                <SelectField
                  label="Amounts in"
                  value={split ? "split" : "one"}
                  onChange={(e) =>
                    remap(
                      e.target.value === "split"
                        ? { amount_col: undefined, sign_col: undefined, debit_col: m!.debit_col ?? 0, credit_col: m!.credit_col ?? 0 }
                        : { amount_col: m!.amount_col ?? 0, debit_col: undefined, credit_col: undefined },
                    )
                  }
                >
                  <option value="one">One column</option>
                  <option value="split">Debit and credit</option>
                </SelectField>
                {split ? colSelect("Debit (out)", "debit_col") : colSelect("Amount", "amount_col")}
                {split ? colSelect("Credit (in)", "credit_col") : colSelect("DB/CR column", "sign_col", true)}
                <SelectField
                  label="Number format"
                  value={m!.decimal}
                  onChange={(e) => remap({ decimal: e.target.value as ImportMapping["decimal"] })}
                >
                  <option value=",">1.250.000,00</option>
                  <option value=".">1,250,000.00</option>
                </SelectField>
              </div>
            ) : null}

            <div className="flex items-end gap-2">
              <div className="w-56">
                <SelectField label="Category for ticked rows" value={bulk} onChange={(e) => setBulk(e.target.value)}>
                  <option value="">Pick one</option>
                  {categories.map((c) => (
                    <option key={c.id} value={c.id}>
                      {c.name} ({c.kind})
                    </option>
                  ))}
                </SelectField>
              </div>
              <Button type="button" size="sm" variant="outline" disabled={!bulk} onClick={applyBulk}>
                Set category
              </Button>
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
                    <th className="p-2">Description</th>
                    <th className="p-2">Category</th>
                    <th className="p-2 text-right">Amount</th>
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
                        {r.description}
                        {r.duplicate ? <span className="text-caption text-dim ml-2">already imported</span> : null}
                        {r.error ? <span className="text-caption text-negative ml-2">line {r.line}: {r.error}</span> : null}
                      </td>
                      <td className="text-caption p-2">{categories.find((c) => c.id === cats[r.line])?.name ?? ""}</td>
                      <td className="p-2 text-right">
                        {r.amount_minor !== undefined ? <Amount currency={account.currency} minor={r.amount_minor} tone="flow" showSign size="sm" /> : null}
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
                rows: picked.map((r) => ({
                  date: r.date!,
                  amount_minor: r.amount_minor!,
                  note: r.description,
                  import_key: r.import_key,
                  category_id: cats[r.line],
                })),
              })
            }
          >
            {parse.isPending ? "Reading…" : `Import ${rowsLabel(picked.length)}`}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
