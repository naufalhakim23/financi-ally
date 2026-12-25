import { LogOut, Plus, X } from "lucide-react";
import { useState } from "react";
import { useNavigate } from "react-router";

import { Page } from "@/components/page";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { authedApi, type Category } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import { useMoneyMutation, useCategories } from "@/lib/money";
import { setPref as setDisplayPref, usePrefs, type Prefs } from "@/lib/prefs";
import { useTheme, type ThemePref } from "@/lib/theme";
import { cn } from "@/lib/utils";

const THEMES: { value: ThemePref; label: string }[] = [
  { value: "system", label: "System" },
  { value: "light", label: "Light" },
  { value: "dark", label: "Dark" },
];

const COUPONS: { value: Prefs["coupons"]; label: string }[] = [
  { value: "gross", label: "Before tax" },
  { value: "net", label: "After 10% tax" },
];
const IDX_UNITS: { value: Prefs["idxUnit"]; label: string }[] = [
  { value: "shares", label: "Shares" },
  { value: "lots", label: "Lots (100 shares)" },
];

function Segmented<T extends string>({
  value,
  options,
  onChange,
  label,
}: {
  value: T;
  options: { value: T; label: string }[];
  onChange: (v: T) => void;
  label: string;
}) {
  return (
    <div role="radiogroup" aria-label={label} className="bg-surface-container inline-flex rounded-md p-0.5">
      {options.map((o) => (
        <button
          key={o.value}
          type="button"
          role="radio"
          aria-checked={value === o.value}
          onClick={() => onChange(o.value)}
          className={cn(
            "text-label rounded-[6px] px-3 py-1.5 transition-colors",
            "focus-visible:ring-focus-ring focus-visible:ring-2 focus-visible:outline-none",
            value === o.value ? "bg-surface text-ink shadow-card font-semibold" : "text-dim",
          )}
        >
          {o.label}
        </button>
      ))}
    </div>
  );
}

function CategoryColumn({ kind, items }: { kind: Category["kind"]; items: Category[] }) {
  const [name, setName] = useState("");
  const create = useMoneyMutation(authedApi.createCategory, { onSuccess: () => setName("") });
  const remove = useMoneyMutation(authedApi.deleteCategory);
  return (
    <div className="space-y-2">
      <p className="text-caption text-faint">{kind === "expense" ? "Expense" : "Income"}</p>
      <ul className="flex flex-wrap gap-1.5">
        {items.map((c) => (
          <li key={c.id} className="bg-surface-container text-label text-ink flex items-center gap-1 rounded-md py-0.5 pr-0.5 pl-2">
            {c.name}
            <Button
              variant="ghost"
              size="icon-xs"
              aria-label={`Delete ${c.name}`}
              onClick={() => remove.mutate(c.id)}
              disabled={remove.isPending}
            >
              <X />
            </Button>
          </li>
        ))}
      </ul>
      <form
        className="flex gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          if (name.trim()) create.mutate({ name, kind });
        }}
      >
        <Input
          value={name}
          onChange={(e) => setName(e.target.value)}
          placeholder={kind === "expense" ? "Food, Transport…" : "Salary, Dividends…"}
          aria-label={`New ${kind} category`}
          className="h-8"
        />
        <Button type="submit" size="icon-sm" variant="outline" aria-label="Add category" disabled={!name.trim() || create.isPending}>
          <Plus />
        </Button>
      </form>
    </div>
  );
}

export function SettingsRoute() {
  const { user, signOut } = useAuth();
  const { pref, setPref } = useTheme();
  const navigate = useNavigate();
  const categories = useCategories().data ?? [];
  const prefs = usePrefs();

  async function onSignOut() {
    await signOut();
    navigate("/login", { replace: true });
  }

  return (
    <Page title="Settings">
      <div className="max-w-2xl space-y-4">
        <Card>
          <CardHeader>
            <CardTitle className="text-headline">Account</CardTitle>
          </CardHeader>
          <CardContent className="space-y-4">
            <div>
              <p className="text-caption text-faint">Signed in as</p>
              <p className="text-body text-ink">{user?.email}</p>
            </div>
            <div>
              <p className="text-caption text-faint">Base currency</p>
              <p className="text-body text-ink tabular font-mono">{user?.base_currency}</p>
            </div>
            <Button variant="outline" onClick={onSignOut} className="gap-2">
              <LogOut className="size-4" />
              Sign out
            </Button>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="text-headline">Categories</CardTitle>
          </CardHeader>
          <CardContent className="grid gap-6 sm:grid-cols-2">
            <CategoryColumn kind="expense" items={categories.filter((c) => c.kind === "expense")} />
            <CategoryColumn kind="income" items={categories.filter((c) => c.kind === "income")} />
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="text-headline">Holdings</CardTitle>
          </CardHeader>
          <CardContent className="space-y-4">
            <div className="space-y-1.5">
              <p className="text-caption text-faint">SBN coupons shown</p>
              <Segmented value={prefs.coupons} options={COUPONS} onChange={(v) => setDisplayPref("coupons", v)} label="SBN coupons shown" />
            </div>
            <div className="space-y-1.5">
              <p className="text-caption text-faint">IDX quantities</p>
              <Segmented value={prefs.idxUnit} options={IDX_UNITS} onChange={(v) => setDisplayPref("idxUnit", v)} label="IDX quantities" />
            </div>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="text-headline">Appearance</CardTitle>
          </CardHeader>
          <CardContent className="space-y-4">
            <Segmented value={pref} options={THEMES} onChange={setPref} label="Appearance" />
            <div className="space-y-1.5">
              <p className="text-caption text-faint">Balances (press H anywhere to flip)</p>
              <Segmented
                value={prefs.hideBalances ? "hidden" : "shown"}
                options={[
                  { value: "hidden", label: "Hidden" },
                  { value: "shown", label: "Shown" },
                ]}
                onChange={(v) => setDisplayPref("hideBalances", v === "hidden")}
                label="Balances"
              />
            </div>
          </CardContent>
        </Card>
      </div>
    </Page>
  );
}
