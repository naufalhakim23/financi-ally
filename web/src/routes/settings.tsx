import { LogOut } from "lucide-react";
import { useNavigate } from "react-router";

import { Page } from "@/components/page";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { useAuth } from "@/lib/auth";
import { useTheme, type ThemePref } from "@/lib/theme";
import { cn } from "@/lib/utils";

const THEMES: { value: ThemePref; label: string }[] = [
  { value: "system", label: "System" },
  { value: "light", label: "Light" },
  { value: "dark", label: "Dark" },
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

export function SettingsRoute() {
  const { user, signOut } = useAuth();
  const { pref, setPref } = useTheme();
  const navigate = useNavigate();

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
            <CardTitle className="text-headline">Appearance</CardTitle>
          </CardHeader>
          <CardContent>
            <Segmented value={pref} options={THEMES} onChange={setPref} label="Appearance" />
          </CardContent>
        </Card>
      </div>
    </Page>
  );
}
