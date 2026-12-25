import { Link, Navigate } from "react-router";

import { Button } from "@/components/ui/button";
import { useAuth } from "@/lib/auth";

// Public front door. Signed-in users go straight to the app.
export function LandingRoute() {
  const { user, loading } = useAuth();
  if (loading) return <div className="bg-background min-h-dvh" />;
  if (user) return <Navigate to="/app" replace />;

  return (
    <div className="bg-background flex min-h-dvh flex-col items-center justify-center gap-4 px-5 text-center">
      <span className="text-label text-faint font-semibold">Financi-Ally</span>
      <h1 className="text-display text-ink max-w-xl font-semibold">Everything you own, in one place.</h1>
      <p className="text-body-lg text-dim max-w-md">
        Cash in any currency, Indonesian and US stocks, SBN bonds and crypto, with your net worth in
        IDR and the news for what you hold.
      </p>
      <div className="flex gap-2">
        <Button asChild size="sm">
          <Link to="/register">Create account</Link>
        </Button>
        <Button asChild size="sm" variant="ghost">
          <Link to="/login">Sign in</Link>
        </Button>
      </div>
    </div>
  );
}
