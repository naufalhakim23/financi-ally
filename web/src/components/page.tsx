import type { ReactNode } from "react";

// Page header used by every v2 screen: one small title, optional actions.
export function Page({ title, actions, children }: { title: string; actions?: ReactNode; children: ReactNode }) {
  return (
    <div className="flex flex-col gap-4">
      <div className="flex h-8 items-center justify-between">
        <h1 className="text-headline text-ink font-semibold">{title}</h1>
        {actions}
      </div>
      {children}
    </div>
  );
}

export function Empty({ children }: { children: ReactNode }) {
  return (
    <div className="border-outline text-body text-dim rounded-lg border border-dashed px-4 py-10 text-center">
      {children}
    </div>
  );
}
