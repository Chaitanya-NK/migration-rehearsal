import type { ReactNode } from "react";
import { Breadcrumb } from "@rehearsal/ui";
import { Link } from "react-router";

type PageProps = {
  title: string;
  description: ReactNode;
  /** The pages above this one. The title is added as the last step. */
  parents?: { label: string; href: string }[];
  actions?: ReactNode;
  children: ReactNode;
};

/** The heading and spacing that every screen shares. */
export function Page({ title, description, parents, actions, children }: PageProps) {
  return (
    <div className="flex flex-col gap-6">
      <title>{`${title} · Rehearsal`}</title>
      <header className="flex flex-wrap items-end justify-between gap-4">
        <div className="min-w-0">
          {parents ? (
            <Breadcrumb
              className="mb-2"
              items={[...parents, { label: title }]}
              renderLink={(item, className) => (
                <Link to={item.href ?? "/"} className={className}>
                  {item.label}
                </Link>
              )}
            />
          ) : null}
          <h1 className="font-display text-[28px] leading-[34px] font-semibold tracking-tight [overflow-wrap:anywhere]">
            {title}
          </h1>
          <div className="mt-1 text-muted">{description}</div>
        </div>
        {actions ? <div className="flex flex-wrap items-center gap-3">{actions}</div> : null}
      </header>
      {children}
    </div>
  );
}
