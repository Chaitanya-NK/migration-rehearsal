import type { CSSProperties, ReactNode } from "react";
import type { Report } from "@rehearsal/api-client";
import { Tooltip } from "@rehearsal/ui";
import { Card } from "@/lib/card";
import { duration } from "@/lib/format";
import {
  byTrouble,
  describeTrouble,
  requestName,
  shortSql,
  toCulprit,
  toTicks,
  toWindow,
} from "./report";

type LockTimelineProps = {
  report: Report;
  /** Opens the details of a statement, by its position from 1. */
  onOpen: (statement: number) => void;
};

const stripes =
  "repeating-linear-gradient(-45deg, var(--kn-danger) 0 6px, color-mix(in srgb, var(--kn-danger) 65%, var(--kn-background)) 6px 12px)";

/** What the migration did, and what it did to every kind of request, side by side. */
export function LockTimeline({ report, onOpen }: LockTimelineProps) {
  const window = toWindow(report);
  const at = (ms: number) => ((ms - window.from) / (window.to - window.from)) * 100;
  const place = (from: number, to: number): CSSProperties => {
    const left = Math.max(0, at(from));
    return { left: `${left}%`, width: `${Math.min(100, at(to)) - left}%` };
  };
  const failed = report.requests.some((r) => r.troubles.some((t) => t.kind === "failed"));

  return (
    <Card
      title="Lock timeline"
      description="What the migration did, and what happened to the requests at the same time. Choose a bar to see its statement."
      aside={
        <div className="flex flex-wrap items-center gap-4 text-muted">
          <Key className="bg-accent-soft">Normal</Key>
          <Key className="bg-danger">Waiting</Key>
          {failed ? <Key style={{ background: stripes }}>Failing</Key> : null}
        </div>
      }
    >
      <div>
        <Lane name="">
          {toTicks(window)
            .filter((ms) => at(ms) < 97)
            .map((ms) => (
              <span
                key={ms}
                className="absolute -translate-x-1/2 font-mono text-xs whitespace-nowrap text-subtle odd:hidden sm:odd:inline"
                style={{ left: `${at(ms)}%` }}
              >
                {ms === 0 ? "0" : duration(ms)}
              </span>
            ))}
        </Lane>
        <Lane name="Migration" strong>
          {report.statements.map((s, i) =>
            s.line === 0 ? null : (
              <Bar
                key={i}
                hint={`${shortSql(s.sql)}, ${duration(s.tookMs)}`}
                style={place(s.startedMs, s.startedMs + s.tookMs)}
                className={`bg-foreground text-background ring-1 ring-surface ${at(s.tookMs) - at(0) < 1 ? "z-10" : ""}`}
                onClick={() => onOpen(i + 1)}
              >
                {shortSql(s.sql)}
              </Bar>
            ),
          )}
        </Lane>
        {report.slowQueryMs ? (
          <Lane name="A slow query of somebody else">
            <Bar
              hint={`A slow query on every table, for ${duration(report.slowQueryMs)}`}
              style={place(window.from, report.slowQueryMs)}
              className="cursor-default bg-warning text-background"
            >
              reads every table
            </Bar>
          </Lane>
        ) : null}
        {byTrouble(report.requests).map((r) => (
          <Lane key={requestName(r)} name={requestName(r)}>
            <span className="absolute inset-x-0 inset-y-[5px] rounded-md bg-accent-soft" />
            {r.troubles.map((t, i) => {
              const culprit = toCulprit(report, r, t);
              return (
                <Bar
                  key={i}
                  hint={
                    describeTrouble(t) +
                    (culprit
                      ? `, because of ${firstWords(report.statements[culprit - 1]!.sql)}`
                      : "")
                  }
                  style={{
                    ...place(t.fromMs, t.toMs),
                    ...(t.kind === "failed" ? { background: stripes } : {}),
                  }}
                  className="bg-danger text-accent-foreground"
                  onClick={culprit ? () => onOpen(culprit) : undefined}
                >
                  {t.kind === "failed" ? "failing" : `waited ${duration(t.longestMs)}`}
                </Bar>
              );
            })}
          </Lane>
        ))}
      </div>
    </Card>
  );
}

const firstWords = (sql: string) => shortSql(sql).split(/\s+/).slice(0, 3).join(" ");

function Key({
  children,
  ...look
}: {
  children: ReactNode;
  className?: string;
  style?: CSSProperties;
}) {
  return (
    <span className="flex items-center gap-2">
      <span {...look} className={`h-2.5 w-5 rounded-[3px] ${look.className ?? ""}`} />
      {children}
    </span>
  );
}

function Lane({ name, strong, children }: { name: string; strong?: boolean; children: ReactNode }) {
  return (
    <div
      className={`grid grid-cols-[112px_minmax(0,1fr)] gap-3 md:grid-cols-[200px_minmax(0,1fr)] ${name ? "border-t border-border" : ""}`}
    >
      <span
        className={`truncate text-xs leading-[34px] md:text-[13px] ${strong ? "font-medium" : "text-muted"}`}
        title={name}
      >
        {name}
      </span>
      <div className={`relative ${name ? "h-[34px]" : "h-6"}`}>{children}</div>
    </div>
  );
}

type BarProps = {
  hint: string;
  style: CSSProperties;
  className: string;
  onClick?: () => void;
  children: ReactNode;
};

function Bar({ hint, style, className, onClick, children }: BarProps) {
  return (
    <Tooltip content={hint} delay={100} className="max-w-80">
      <button
        type="button"
        aria-label={hint}
        onClick={onClick}
        style={style}
        className={`absolute inset-y-[5px] min-w-1 cursor-pointer overflow-hidden rounded-[5px] text-left text-xs leading-6 font-medium whitespace-nowrap outline-none hover:brightness-110 focus-visible:ring-2 focus-visible:ring-foreground focus-visible:ring-offset-1 ${className}`}
      >
        {/* The label disappears when the bar is too short for it. */}
        <span className="flex h-6 flex-wrap overflow-hidden px-2">
          <span className="w-0 grow-0" />
          <span>{children}</span>
        </span>
      </button>
    </Tooltip>
  );
}
