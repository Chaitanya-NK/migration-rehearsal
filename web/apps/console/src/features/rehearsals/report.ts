import type { Report, Verdict } from "@rehearsal/api-client";
import { count, duration } from "@/lib/format";

export type Statement = Report["statements"][number];
export type Finding = Report["findings"][number];
export type Requests = Report["requests"][number];
export type Trouble = Requests["troubles"][number];

export const requestName = ({ kind, table }: Requests) =>
  kind === "read" ? `Reads from ${table}` : `Writes to ${table}`;

/** The statement on one line. A block that tries again shows what it tries. */
export function shortSql(sql: string): string {
  const [, tried] = /^DO \$retry_*\$.*?LOOP\s+BEGIN\s+(.*?);\s+EXIT;/s.exec(sql) ?? [];
  const line = (tried ?? sql).replace(/\s+/g, " ");
  return tried ? `${line} (with retries)` : line;
}

/** The report in one sentence, and the reason in another. */
export function toHeadline(report: Report): { title: string; text: string } {
  const [worst] = report.findings.filter((f) => f.level !== "note");
  if (!worst) {
    const wait = Math.max(0, ...report.requests.map(longestWait));
    return {
      title: "This migration is safe to run",
      text:
        wait > 0
          ? `The longest wait was ${duration(wait)}, which is within your limits.`
          : "Nothing got in the way of the traffic during the rehearsal.",
    };
  }
  const failsAt = /^The migration fails: (.*)$/s.exec(worst.text);
  if (failsAt) return { title: "This migration does not work", text: failsAt[1]! };

  const broken = report.requests.filter((r) => r.failed > 0);
  if (broken.length > 0) {
    const tables = [...new Set(broken.map((r) => r.table))].join(" and ");
    return { title: `This migration breaks the requests to ${tables}`, text: worst.text };
  }
  const waiting = report.requests.filter((r) => r.troubles.some((t) => t.kind === "waited"));
  const longest = Math.max(0, ...waiting.flatMap((r) => r.troubles.map((t) => t.longestMs)));
  if (waiting.length > 0) {
    const kinds = new Set(waiting.map((r) => r.kind));
    const what = kinds.size > 1 ? "Reads and writes" : kinds.has("read") ? "Reads" : "Writes";
    const tables = [...new Set(waiting.map((r) => r.table))].join(" and ");
    return {
      title: `${what} on ${tables} had to wait for up to ${duration(longest)}`,
      text: worst.text,
    };
  }
  return { title: `This migration is ${worst.level} on a big table`, text: worst.text };
}

export type Entry = {
  statement: Statement;
  /** The position in the report, from 1. */
  number: number;
  level: Verdict;
  findings: Finding[];
};

const badness = { safe: 0, note: 0, risky: 1, dangerous: 2 };

/** Every statement of the user, with everything that we found about it. */
export function toEntries(report: Report): Entry[] {
  return report.statements.flatMap((statement, i) => {
    const findings = report.findings.filter((f) => f.statement === i + 1);
    // We added BEGIN and COMMIT ourselves, so there is nothing to say about them.
    if (statement.line === 0 && findings.length === 0) return [];
    const level = findings.reduce<Verdict>(
      (worst, f) => (f.level !== "note" && badness[f.level] > badness[worst] ? f.level : worst),
      "safe",
    );
    return { statement, number: i + 1, level, findings };
  });
}

/** Lines of the migration that need attention, from 1. */
export function toMarkedLines(entries: Entry[]): number[] {
  return entries
    .filter((e) => e.level !== "safe" && e.statement.line > 0)
    .flatMap(({ statement }) => statement.sql.split("\n").map((_, i) => statement.line + i));
}

/** The part of the time that the timeline shows, in milliseconds. */
export function toWindow(report: Report): { from: number; to: number } {
  const end = Math.max(
    20,
    ...report.statements.map((s) => s.startedMs + s.tookMs),
    ...report.requests.flatMap((r) => r.troubles.map((t) => t.toMs)),
  );
  const margin = Math.min(end * 0.15, 3_000);
  return { from: -margin, to: end + margin };
}

/** Round times for the axis, at most seven. */
export function toTicks({ from, to }: { from: number; to: number }): number[] {
  const rough = (to - from) / 7;
  const power = 10 ** Math.floor(Math.log10(rough));
  const step = [1, 2, 5, 10].map((n) => n * power).find((s) => s >= rough)!;
  const ticks: number[] = [];
  for (let n = 0; n * step <= to; n++) ticks.push(n * step);
  return ticks;
}

/** Finds the statement that caused a trouble. Returns its position, from 1. */
export function toCulprit(report: Report, requests: Requests, trouble: Trouble) {
  if (trouble.kind === "failed") {
    // The engine finds it in the same way: a change to a table locks it completely.
    const last = report.statements.findLastIndex(
      (s) =>
        s.startedMs <= trouble.toMs &&
        s.locks.some((l) => l.table === requests.table && l.blocksReads),
    );
    return last + 1 || undefined;
  }
  let culprit: number | undefined;
  let longest = 0;
  report.statements.forEach((statement, i) => {
    for (const lock of statement.locks) {
      const blocks = requests.kind === "read" ? lock.blocksReads : lock.blocksWrites;
      const together =
        Math.min(trouble.toMs, statement.startedMs + lock.heldMs) -
        Math.max(trouble.fromMs, statement.startedMs);
      if (lock.table === requests.table && blocks && together > longest) {
        longest = together;
        culprit = i + 1;
      }
    }
  });
  // Without such a lock, the requests waited for rows that a statement had changed.
  const waits = (s: Statement) => s.waits.some((w) => w.table === requests.table);
  return culprit ?? (report.statements.findIndex(waits) + 1 || undefined);
}

/** Those with trouble come first. */
export const byTrouble = (requests: Requests[]) =>
  requests.toSorted((a, b) => worstOf(b) - worstOf(a));

const worstOf = (r: Requests) => (r.failed > 0 ? Infinity : longestWait(r));

export const longestWait = (r: Requests) =>
  Math.max(0, ...r.troubles.filter((t) => t.kind === "waited").map((t) => t.longestMs));

export function describeTrouble({ kind, requests, longestMs }: Trouble) {
  const some = `${count(requests)} request${requests === 1 ? "" : "s"}`;
  return kind === "failed" ? `${some} failed` : `${some} waited, up to ${duration(longestMs)}`;
}
