import { useState } from "react";
import { Navigate, useNavigate } from "react-router";
import { toast } from "sonner";

import { Field } from "@/components/field";
import { ErrorState } from "@/components/states";
import { Button } from "@/components/ui/button";
import { HTTPError, authedApi } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import { AuthShell } from "@/routes/auth-shell";

export function VerifyEmailRoute() {
  const { user, loading, verifyEmail, signOut } = useAuth();
  const navigate = useNavigate();
  const [code, setCode] = useState("");
  const [failure, setFailure] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  if (loading) return null;
  if (!user) return <Navigate to="/login" replace />;
  if (user.email_verified) return <Navigate to="/app" replace />;

  async function onSubmit(e: React.FormEvent) {
    e.preventDefault();
    setFailure(null);
    if (!/^\d{6}$/.test(code.trim())) {
      setFailure("Enter the 6-digit code from the email.");
      return;
    }
    setBusy(true);
    try {
      await verifyEmail(code.trim());
      navigate("/app", { replace: true });
    } catch (err) {
      setFailure(
        err instanceof HTTPError && err.status === 400
          ? "That code is wrong, expired, or already used. Send a new one."
          : err instanceof HTTPError && err.status === 429
            ? "Too many attempts. Wait a minute and try again."
            : "Couldn't check the code. Check your connection and try again.",
      );
    } finally {
      setBusy(false);
    }
  }

  async function resend() {
    try {
      await authedApi.resendVerification();
      toast.success("If a minute has passed, a new code is on its way.");
    } catch {
      toast.error("Couldn't send a new code.");
    }
  }

  return (
    <AuthShell
      title="Confirm your email"
      subtitle={`We sent a 6-digit code to ${user.email}. It expires in 15 minutes.`}
      footer={
        <>
          Wrong address?{" "}
          <button
            type="button"
            onClick={() => signOut().then(() => navigate("/register"))}
            className="text-info-strong font-semibold hover:underline"
          >
            Start over
          </button>
        </>
      }
    >
      <form onSubmit={onSubmit} className="space-y-4" noValidate>
        {failure ? <ErrorState message={failure} /> : null}
        <Field
          label="Code"
          inputMode="numeric"
          autoComplete="one-time-code"
          maxLength={6}
          value={code}
          onChange={(e) => setCode(e.target.value)}
        />
        <Button type="submit" className="w-full" disabled={busy}>
          {busy ? "Checking…" : "Confirm"}
        </Button>
        <Button type="button" variant="ghost" className="w-full" onClick={resend}>
          Send a new code
        </Button>
      </form>
    </AuthShell>
  );
}
