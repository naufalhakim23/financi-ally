import { QueryClientProvider } from "@tanstack/react-query";
import { lazy } from "react";
import { BrowserRouter, Navigate, Route, Routes } from "react-router";

import { Toaster } from "@/components/ui/sonner";
import { AuthProvider } from "@/lib/auth";
import { queryClient } from "@/lib/query";
import { ThemeProvider } from "@/lib/theme";
import { AppLayout } from "@/routes/app-layout";
import { ForgotPasswordRoute } from "@/routes/forgot-password";
import { LandingRoute } from "@/routes/landing";
import { LoginRoute } from "@/routes/login";
import { RegisterRoute } from "@/routes/register";
import { ResetPasswordRoute } from "@/routes/reset-password";
import { VerifyEmailRoute } from "@/routes/verify-email";

// The signed-in screens (and lightweight-charts with them) load on first use,
// so the landing page and sign-in stay small.
const page = <K extends string>(load: () => Promise<Record<K, React.ComponentType>>, name: K) =>
  lazy(() => load().then((m) => ({ default: m[name] })));
const OverviewRoute = page(() => import("@/routes/overview"), "OverviewRoute");
const AccountsRoute = page(() => import("@/routes/accounts"), "AccountsRoute");
const HoldingsRoute = page(() => import("@/routes/holdings"), "HoldingsRoute");
const SettingsRoute = page(() => import("@/routes/settings"), "SettingsRoute");

export default function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <ThemeProvider>
        <BrowserRouter>
          <AuthProvider>
            <Routes>
              <Route path="/" element={<LandingRoute />} />
              <Route path="/login" element={<LoginRoute />} />
              <Route path="/register" element={<RegisterRoute />} />
              <Route path="/forgot-password" element={<ForgotPasswordRoute />} />
              <Route path="/reset-password" element={<ResetPasswordRoute />} />
              <Route path="/verify-email" element={<VerifyEmailRoute />} />
              <Route path="/app" element={<AppLayout />}>
                <Route index element={<OverviewRoute />} />
                <Route path="accounts" element={<AccountsRoute />} />
                <Route path="holdings" element={<HoldingsRoute />} />
                <Route path="settings" element={<SettingsRoute />} />
              </Route>
              <Route path="*" element={<Navigate to="/app" replace />} />
            </Routes>
            <Toaster />
          </AuthProvider>
        </BrowserRouter>
      </ThemeProvider>
    </QueryClientProvider>
  );
}
