import { type ReactNode, useRef, useState } from "react";
import type { Rehearsal, Report } from "@rehearsal/api-client";
import { Accordion, AccordionItem, Alert, CodeBlock, DataList, StatCard } from "@rehearsal/ui";
import { Card } from "@/lib/card";
import { count, duration, exactTime } from "@/lib/format";
import { GrowthCard } from "./growth-card";
import { LockTimeline } from "./lock-timeline";
import { type Entry, longestWait, shortSql, toEntries, toHeadline, toMarkedLines } from "./report";
import { SaferCard } from "./safer-card";
import { StatusBadge } from "@/lib/status-badge";
import { useReport } from "./use-report";

const tones = { dangerous: "danger", risky: "warning", safe: "success" } as const;

type ReportViewProps = { rehearsal: Rehearsal; onCompare: () => void };

/** The report of a rehearsal, or the reason why there is none. */
export function ReportView({ rehearsal, onCompare }: ReportViewProps) {
  const { data: report, error } = useReport(rehearsal);

  if (rehearsal.status !== "finished") return <NoReport rehearsal={rehearsal} />;
  if (error) {
    return (
      <Alert tone="danger" title="The report could not be loaded">
        {error.message}
      </Alert>
    );
  }
  return report ? <Loaded rehearsal={rehearsal} report={report} onCompare={onCompare} /> : null;
}

function Loaded({ rehearsal, report, onCompare }: ReportViewProps & { report: Report }) {
  const headline = toHeadline(report);
  const entries = toEntries(report);
  const [open, setOpen] = useState(() =>
    String(entries.find((e) => e.level !== "safe")?.number ?? ""),
  );
  const details = useRef<HTMLDivElement>(null);
  const show = (statement: number) => {
    setOpen(String(statement));
    details.current?.scrollIntoView({ behavior: "smooth", block: "start" });
  };

  return (
    <div className="flex flex-col gap-6">
      <Alert tone={tones[report.verdict]} title={headline.title}>
        {headline.text}
      </Alert>
      {report.safer && !rehearsal.saferOf ? (
        <SaferCard original={rehearsal} plan={report.safer} onCompare={onCompare} />
      ) : null}
      <LockTimeline report={report} onOpen={show} />
      <Numbers report={report} />
      {report.growth ? <GrowthCard versions={[{ growth: report.growth }]} /> : null}
      <div className="grid items-start gap-6 xl:grid-cols-[minmax(0,1fr)_360px]">
        <div ref={details} className="flex min-w-0 scroll-mt-6 flex-col gap-6">
          <Card
            title="Statement by statement"
            description="What each one locked, and who had to wait for it."
          >
            <Accordion type="single" collapsible value={open} onValueChange={setOpen}>
              {entries.map((entry) => (
                <AccordionItem
                  key={entry.number}
                  value={String(entry.number)}
                  title={
                    <span className="flex min-w-0 flex-1 flex-wrap items-center gap-x-3 gap-y-1.5">
                      <StatusBadge status="finished" verdict={entry.level} />
                      <span className="min-w-0 truncate font-mono text-[13px]">
                        {shortSql(entry.statement.sql)}
                      </span>
                    </span>
                  }
                >
                  <Details entry={entry} />
                </AccordionItem>
              ))}
            </Accordion>
            {report.findings
              .filter((f) => f.statement === 0)
              .map((f, i) => (
                <Alert key={i} tone={f.level === "dangerous" ? "danger" : "warning"}>
                  {f.text}
                </Alert>
              ))}
          </Card>
          <CodeBlock
            files={{ name: `${rehearsal.name}.sql`, language: "sql", code: rehearsal.migrationSql }}
            highlight={toMarkedLines(entries)}
          />
        </div>
        <Conditions rehearsal={rehearsal} report={report} />
      </div>
    </div>
  );
}

function Numbers({ report }: { report: Report }) {
  const troubles = report.requests.flatMap((r) => r.troubles);
  const affected = report.requests.filter((r) => r.troubles.length > 0).length;
  const waited = Math.max(0, ...report.requests.map(longestWait));
  const slowest = (kind: "read" | "write") => {
    const own = report.requests.filter((r) => r.kind === kind);
    return {
      now: Math.max(0, ...own.map((r) => Math.max(r.slowestMs, longestWait(r)))),
      usual: Math.max(0, ...own.map((r) => r.usualMs)),
    };
  };
  const cards = [
    {
      label: "Longest wait",
      value: waited > 0 ? duration(waited) : "None",
      bad: waited >= 200,
      hint: "nobody waited over 100 ms",
    },
    {
      label: "Requests in trouble",
      value: count(troubles.reduce((sum, t) => sum + t.requests, 0)),
      bad: affected > 0,
      hint: `${affected} of ${report.requests.length} kinds of request`,
    },
    ...(["write", "read"] as const).map((kind) => {
      const { now, usual } = slowest(kind);
      return {
        label: `Slowest ${kind}`,
        value: now > 0 ? duration(now) : "–",
        bad: now >= 200,
        hint: now > 0 ? `usually under ${duration(usual)}` : "it was too quick to meet any",
      };
    }),
  ];
  return (
    <div className="grid grid-cols-2 gap-3 sm:gap-4 xl:grid-cols-4">
      {cards.map(({ label, value, bad, hint }) => (
        <StatCard
          key={label}
          label={label}
          value={<span className={bad ? "text-danger" : undefined}>{value}</span>}
          hint={label === "Longest wait" && waited > 0 ? "of a single request" : hint}
        />
      ))}
    </div>
  );
}

function Details({ entry: { statement, level, findings } }: { entry: Entry }) {
  const evidence = [
    { label: "Took", value: duration(statement.tookMs) },
    ...(statement.queuedMs > 0
      ? [{ label: "Waited for its own lock", value: duration(statement.queuedMs) }]
      : []),
    ...statement.locks.map((lock) => ({
      label: `Lock on ${lock.table}`,
      value: `${lock.mode}, ${duration(lock.heldMs)}`,
      hint: lock.blocksReads
        ? "stops reads and writes"
        : lock.blocksWrites
          ? "stops writes"
          : "stops nobody",
    })),
    ...statement.waits.map((wait) => ({
      label: `Others waited on ${wait.table}`,
      value: duration(wait.longestMs),
      hint: `for ${wait.for === "a row" ? "a changed row" : wait.for}`,
    })),
  ];
  return (
    <div className="flex flex-col gap-3">
      {findings.map((f, i) => (
        <p key={i} className={f.level === "note" ? "text-subtle" : "text-foreground"}>
          {f.level === "note" ? <strong className="font-medium">Advice: </strong> : null}
          {f.text}
        </p>
      ))}
      {level === "safe" ? <p>This did not get in the way of anybody.</p> : null}
      <dl className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
        {evidence.map((e, i) => (
          <div key={i} className="rounded-xl bg-surface-raised px-3.5 py-2.5">
            <dt className="text-xs text-muted">{e.label}</dt>
            <dd className="font-mono text-[13px] text-foreground">{e.value}</dd>
            {"hint" in e ? <dd className="text-xs text-subtle">{e.hint}</dd> : null}
          </div>
        ))}
      </dl>
    </div>
  );
}

function Conditions({ rehearsal, report }: { rehearsal: Rehearsal; report: Report }) {
  const { settings, startedAt, finishedAt } = rehearsal;
  return (
    <Card title="Test conditions">
      <DataList
        size="sm"
        labelWidth={120}
        items={[
          { label: "PostgreSQL", value: settings.postgresVersion },
          ...report.tables.map((t) => ({
            label: t.name,
            value:
              t.realRows && t.realRows > t.rows
                ? `${count(t.rows)} of ${count(t.realRows)} rows`
                : `${count(t.rows)} rows`,
          })),
          { label: "Traffic", value: `${count(settings.trafficRate ?? 0)} requests per second` },
          ...(settings.slowQuerySeconds
            ? [{ label: "Slow query", value: `${settings.slowQuerySeconds} s, on every table` }]
            : []),
          { label: "One transaction", value: settings.oneTransaction ? "Yes" : "No" },
          { label: "Limits", value: "2 CPUs, 2 GB of memory" },
          ...(startedAt && finishedAt
            ? [
                { label: "Started", value: exactTime(startedAt) },
                { label: "Took", value: duration(Date.parse(finishedAt) - Date.parse(startedAt)) },
              ]
            : []),
        ]}
      />
      <p className="text-xs text-subtle">
        A rehearsal is an estimate. The hardware and the traffic in production are different.
      </p>
    </Card>
  );
}

/** Says why a rehearsal that is over has no report. */
export function NoReport({ rehearsal, action }: { rehearsal: Rehearsal; action?: ReactNode }) {
  if (rehearsal.status === "cancelled") {
    return (
      <Alert tone="info" title="This rehearsal was cancelled" className="w-full" action={action}>
        Its throwaway database is gone, and there is no verdict.
      </Alert>
    );
  }
  return (
    <Alert tone="danger" title="This rehearsal has no result" className="w-full" action={action}>
      {rehearsal.problem}
    </Alert>
  );
}
