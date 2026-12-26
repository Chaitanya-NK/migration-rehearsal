import type { ReactNode } from "react";

type CardProps = { title: string; description?: ReactNode; aside?: ReactNode; children: ReactNode };

/** A titled box. The aside sits on the right of the title. */
export function Card({ title, description, aside, children }: CardProps) {
  return (
    <section className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h2 className="font-display text-[17px] leading-6 font-semibold">{title}</h2>
          {description ? <p className="mt-0.5 text-muted">{description}</p> : null}
        </div>
        {aside}
      </div>
      {children}
    </section>
  );
}
