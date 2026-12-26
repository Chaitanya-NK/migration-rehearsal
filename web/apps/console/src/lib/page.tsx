import type { ReactNode } from "react";

type PageProps = { title: string; description: string; actions?: ReactNode; children: ReactNode };

/** The heading and spacing that every screen shares. */
export function Page({ title, description, actions, children }: PageProps) {
  return (
    <div className="flex flex-col gap-6">
      <title>{`${title} · Rehearsal`}</title>
      <header className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h1 className="font-display text-[28px] leading-[34px] font-semibold tracking-tight">
            {title}
          </h1>
          <p className="mt-1 text-muted">{description}</p>
        </div>
        {actions}
      </header>
      {children}
    </div>
  );
}
