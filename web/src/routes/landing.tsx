import { lazy, Suspense } from "react";
import { Link, Navigate } from "react-router";

import { Button } from "@/components/ui/button";
import { useAuth } from "@/lib/auth";

// Loaded after first paint, so the headline never waits on WebGL.
const HeroShader = lazy(() => import("@/components/hero-shader").then((m) => ({ default: m.HeroShader })));

// Public front door. Signed-in users go straight to the app.
export function LandingRoute() {
  const { user, loading } = useAuth();
  if (loading) return <div className="bg-background min-h-dvh" />;
  if (user) return <Navigate to="/app" replace />;

  return (
    <div className="bg-background relative isolate flex min-h-dvh flex-col items-center justify-center gap-4 overflow-hidden px-5 text-center">
      {/* Static fallback under the shader: what reduced-motion and no-WebGL users see. */}
      <div aria-hidden className="absolute inset-0 -z-10 bg-[radial-gradient(ellipse_at_50%_120%,var(--color-chart-1-wash),transparent_60%)]">
        <Suspense>
          <HeroShader />
        </Suspense>
      </div>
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
