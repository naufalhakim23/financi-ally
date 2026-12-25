import { Search } from "lucide-react";
import { useEffect, useState } from "react";
import { useNavigate } from "react-router";

import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog";
import { useAccounts, useHoldings } from "@/lib/money";
import { setPref, usePrefs } from "@/lib/prefs";
import { useTheme } from "@/lib/theme";
import { cn } from "@/lib/utils";

type Item = { label: string; hint?: string; run: () => void };

/**
 * ⌘K / Ctrl+K: jump to a screen, a holding or an account, or flip a display
 * setting. A filtered list, not fuzzy search: a personal portfolio has tens
 * of rows, so substring matching finds everything.
 */
export function CommandPalette() {
  const [open, setOpen] = useState(false);
  const [q, setQ] = useState("");
  const [active, setActive] = useState(0);
  const navigate = useNavigate();
  const holdings = useHoldings().data ?? [];
  const accounts = useAccounts().data ?? [];
  const { hideBalances } = usePrefs();
  const { pref, setPref: setTheme } = useTheme();

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key.toLowerCase() === "k" && (e.metaKey || e.ctrlKey)) {
        e.preventDefault();
        setOpen((o) => !o);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  const go = (to: string) => () => navigate(to);
  const items: Item[] = [
    { label: "Overview", hint: "Screen", run: go("/app") },
    { label: "Accounts", hint: "Screen", run: go("/app/accounts") },
    { label: "Holdings", hint: "Screen", run: go("/app/holdings") },
    { label: "Settings", hint: "Screen", run: go("/app/settings") },
    ...holdings.map((h) => ({
      label: `${h.instrument.symbol} · ${h.instrument.name}`,
      hint: "Holding",
      run: go(`/app/holdings?id=${h.instrument.id}`),
    })),
    ...accounts.filter((a) => !a.archived).map((a) => ({ label: a.name, hint: "Account", run: go(`/app/accounts?id=${a.id}`) })),
    { label: hideBalances ? "Show balances" : "Hide balances", hint: "H", run: () => setPref("hideBalances", !hideBalances) },
    { label: pref === "light" ? "Dark theme" : "Light theme", hint: "Theme", run: () => setTheme(pref === "light" ? "dark" : "light") },
  ];
  const shown = items.filter((i) => i.label.toLowerCase().includes(q.trim().toLowerCase()));
  const pick = (i?: Item) => {
    if (!i) return;
    setOpen(false);
    i.run();
  };

  return (
    <Dialog
      open={open}
      onOpenChange={(o) => {
        setOpen(o);
        setQ("");
        setActive(0);
      }}
    >
      <DialogContent showCloseButton={false} className="top-[20%] translate-y-0 gap-0 p-0 sm:max-w-md">
        <DialogTitle className="sr-only">Go to</DialogTitle>
        <div className="border-outline flex items-center gap-2 border-b px-3">
          <Search className="text-faint size-4" />
          <input
            autoFocus
            value={q}
            onChange={(e) => {
              setQ(e.target.value);
              setActive(0);
            }}
            onKeyDown={(e) => {
              if (e.key === "ArrowDown") setActive((a) => Math.min(a + 1, shown.length - 1));
              else if (e.key === "ArrowUp") setActive((a) => Math.max(a - 1, 0));
              else if (e.key === "Enter") pick(shown[active]);
              else return;
              e.preventDefault();
            }}
            placeholder="Go to a screen, holding or account…"
            aria-label="Search"
            aria-controls="palette-list"
            aria-activedescendant={shown[active] ? `palette-${active}` : undefined}
            className="text-body text-ink placeholder:text-faint h-11 flex-1 bg-transparent outline-none"
          />
        </div>
        <ul id="palette-list" role="listbox" className="max-h-80 overflow-y-auto p-1">
          {shown.length === 0 ? <li className="text-body text-dim px-3 py-6 text-center">Nothing matches.</li> : null}
          {shown.map((i, n) => (
            <li
              key={i.label + n}
              id={`palette-${n}`}
              role="option"
              aria-selected={n === active}
              onMouseMove={() => setActive(n)}
              onClick={() => pick(i)}
              className={cn(
                "text-body flex h-9 cursor-pointer items-center justify-between gap-3 rounded-md px-2",
                n === active ? "bg-surface-container-high text-ink" : "text-dim",
              )}
            >
              <span className="truncate">{i.label}</span>
              {i.hint ? <span className="text-caption text-faint shrink-0">{i.hint}</span> : null}
            </li>
          ))}
        </ul>
      </DialogContent>
    </Dialog>
  );
}
