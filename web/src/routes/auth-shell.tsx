import { useQuery } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { Link, useSearchParams } from "react-router";

import { ErrorState } from "@/components/states";
import { buttonVariants } from "@/components/ui/button";
import { api } from "@/lib/api";

// One frame for every unauthenticated screen: centered card, brand above,
// supporting link below. Keeping it here means the four auth routes differ only
// in their fields, which is the only thing that should differ.
export function AuthShell({
  title,
  subtitle,
  children,
  footer,
}: {
  title: string;
  subtitle?: string;
  children: ReactNode;
  footer?: ReactNode;
}) {
  return (
    <div className="bg-background flex min-h-dvh flex-col items-center justify-center px-4 py-10">
      <div className="w-full max-w-sm">
        <Link to="/" className="mb-8 block text-center">
          <span className="text-headline text-ink font-semibold">Financi-Ally</span>
        </Link>

        <div className="bg-surface border-outline shadow-card rounded-xl border p-6">
          <h1 className="text-title text-ink font-bold">{title}</h1>
          {subtitle ? <p className="text-body text-dim mt-1">{subtitle}</p> : null}
          <div className="mt-6">{children}</div>
        </div>

        {footer ? <div className="text-body text-dim mt-6 text-center">{footer}</div> : null}
      </div>
    </div>
  );
}

const providerNames = { google: "Google", github: "GitHub", microsoft: "Microsoft" } as const;

const oauthErrors: Record<string, string> = {
  failed: "That sign-in didn't go through. Try again.",
  cancelled: "Sign-in was cancelled.",
  unverified: "That account has no verified email address, so it can't be used here.",
};

// A button per provider the server has configured, and nothing at all when it
// has none. Each is a plain link: the server runs the whole redirect dance and
// lands on /app with the session cookie set, which the auth provider picks up
// on boot the same way it does after a reload.
export function SocialSignIn() {
  const [params] = useSearchParams();
  const { data } = useQuery({ queryKey: ["auth-providers"], queryFn: api.providers, staleTime: Infinity });
  const providers = data?.providers ?? [];
  const error = oauthErrors[params.get("oauth") ?? ""];
  if (!providers.length && !error) return null;
  return (
    <div className="mb-4 space-y-2">
      {error ? <ErrorState message={error} /> : null}
      {providers.map((id) => (
        <a
          key={id}
          href={`/api/auth/oauth/${id}/start`}
          className={buttonVariants({ variant: "outline", className: "w-full" })}
        >
          Continue with {providerNames[id]}
        </a>
      ))}
      {providers.length ? (
        <div className="text-caption text-dim flex items-center gap-3 pt-2">
          <span className="bg-outline h-px flex-1" />
          or
          <span className="bg-outline h-px flex-1" />
        </div>
      ) : null}
    </div>
  );
}
