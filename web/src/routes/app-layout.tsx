import { CandlestickChart, Eye, EyeOff, LayoutDashboard, Menu, Search, Settings, Wallet } from "lucide-react";
import { Suspense, useState } from "react";
import { NavLink, Navigate, Outlet, useLocation } from "react-router";

import { LoadingRows } from "@/components/states";
import { Button } from "@/components/ui/button";
import { Sheet, SheetContent, SheetTitle, SheetTrigger } from "@/components/ui/sheet";
import { CommandPalette } from "@/components/command-palette";
import { useAuth } from "@/lib/auth";
import { useShortcut } from "@/lib/money";
import { setPref, usePrefs } from "@/lib/prefs";
import { cn } from "@/lib/utils";

// Orca-style shell: a narrow sidebar with a flat list of four screens, and a
// dense content column. Collapses to a drawer below `md`.

const NAV = [
  { to: "/app", label: "Overview", icon: LayoutDashboard, end: true },
  { to: "/app/accounts", label: "Accounts", icon: Wallet },
  { to: "/app/holdings", label: "Holdings", icon: CandlestickChart },
];

const linkClass = ({ isActive }: { isActive: boolean }) =>
  cn(
    "text-body flex items-center gap-2 rounded-md px-2 py-1.5 transition-colors",
    "focus-visible:ring-focus-ring focus-visible:ring-2 focus-visible:outline-none",
    isActive
      ? "bg-surface-container-high text-ink font-medium"
      : "text-dim hover:bg-surface-container hover:text-ink",
  );

const mod = typeof navigator !== "undefined" && /Mac|iP/.test(navigator.platform) ? "⌘" : "Ctrl ";

function SidebarContent({ onNavigate }: { onNavigate?: () => void }) {
  const { user } = useAuth();
  const { hideBalances } = usePrefs();
  const Toggle = hideBalances ? EyeOff : Eye;
  return (
    <div className="flex h-full flex-col gap-4 p-2">
      <div className="text-label text-ink px-2 pt-2 font-semibold">Financi-Ally</div>
      <nav className="flex flex-col gap-0.5">
        {NAV.map(({ to, label, icon: Icon, end }) => (
          <NavLink key={to} to={to} end={end} onClick={onNavigate} className={linkClass}>
            <Icon className="size-4 shrink-0" strokeWidth={1.75} />
            {label}
          </NavLink>
        ))}
      </nav>
      <div className="border-outline mt-auto flex flex-col gap-0.5 border-t pt-2">
        <button
          type="button"
          aria-pressed={hideBalances}
          onClick={() => setPref("hideBalances", !hideBalances)}
          className={linkClass({ isActive: false })}
          title="Hide balances (H)"
        >
          <Toggle className="size-4 shrink-0" strokeWidth={1.75} />
          <span className="flex-1 text-left">{hideBalances ? "Show balances" : "Hide balances"}</span>
          <kbd className="text-caption text-faint font-mono">H</kbd>
        </button>
        <button
          type="button"
          onClick={() => window.dispatchEvent(new KeyboardEvent("keydown", { key: "k", metaKey: true, ctrlKey: true }))}
          className={linkClass({ isActive: false })}
        >
          <Search className="size-4 shrink-0" strokeWidth={1.75} />
          <span className="flex-1 text-left">Go to…</span>
          <kbd className="text-caption text-faint font-mono">{mod}K</kbd>
        </button>
        <NavLink to="/app/settings" onClick={onNavigate} className={linkClass}>
          <Settings className="size-4 shrink-0" strokeWidth={1.75} />
          Settings
        </NavLink>
        <span className="text-caption text-faint truncate px-2 pt-1">{user?.email}</span>
      </div>
    </div>
  );
}

export function AppLayout() {
  const { user, loading } = useAuth();
  const location = useLocation();
  const [drawerOpen, setDrawerOpen] = useState(false);
  const { hideBalances } = usePrefs();
  useShortcut("h", () => setPref("hideBalances", !hideBalances));

  // Never decide before the boot refresh settles, or a reload bounces an
  // authenticated user to the login screen.
  if (loading) {
    return (
      <div className="bg-background flex min-h-dvh items-center justify-center">
        <span className="sr-only">Loading</span>
      </div>
    );
  }
  if (!user) {
    const from = location.pathname + location.search + location.hash;
    return <Navigate to="/login" replace state={{ from }} />;
  }
  if (!user.email_verified) return <Navigate to="/verify-email" replace />;

  return (
    <div className="bg-background flex min-h-dvh">
      <CommandPalette />
      <aside className="border-outline bg-surface sticky top-0 hidden h-dvh w-52 shrink-0 border-r md:block">
        <SidebarContent />
      </aside>

      <div className="flex min-w-0 flex-1 flex-col">
        <header className="border-outline flex h-10 items-center border-b px-2 md:hidden">
          <Sheet open={drawerOpen} onOpenChange={setDrawerOpen}>
            <SheetTrigger asChild>
              <Button variant="ghost" size="icon" aria-label="Open menu">
                <Menu className="size-4" />
              </Button>
            </SheetTrigger>
            <SheetContent side="left" className="w-56 p-0">
              <SheetTitle className="sr-only">Navigation</SheetTitle>
              <SidebarContent onNavigate={() => setDrawerOpen(false)} />
            </SheetContent>
          </Sheet>
        </header>

        <main className="min-w-0 flex-1 px-4 py-4 md:px-6">
          <Suspense fallback={<LoadingRows />}>
            <Outlet />
          </Suspense>
        </main>
      </div>
    </div>
  );
}
