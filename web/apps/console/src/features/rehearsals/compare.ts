import type { RehearsalEvent, Report } from "@rehearsal/api-client";
import { count, duration } from "@/lib/format";
import { longestWait } from "./report";

export type Point = { time: string; original?: number; safer?: number };

/** The answers per second of both runs. In both, the migration starts at 0. */
export function toAnswers(original: RehearsalEvent[], safer: RehearsalEvent[]): Point[] {
  const seconds = new Map<number, Omit<Point, "time">>();
  const add = (key: "original" | "safer", events: RehearsalEvent[]) => {
    const start = events.find((e) => e.stage === "migration");
    if (!start) return;
    for (const { at, traffic } of events) {
      if (!traffic) continue;
      const second = Math.round((Date.parse(at) - Date.parse(start.at)) / 1_000);
      seconds.set(second, { ...seconds.get(second), [key]: traffic.answered });
    }
  };
  add("original", original);
  add("safer", safer);
  return [...seconds]
    .toSorted(([a], [b]) => a - b)
    .map(([second, values]) => ({ time: `${second} s`, ...values }));
}

/** From the first statement to the end of the last one. */
export const migrationTime = (report: Report) =>
  Math.max(0, ...report.statements.map((s) => s.startedMs + s.tookMs));

/** The slowest request of all, whether it waited or not. */
export const slowestRequest = (report: Report, kind?: "read" | "write") =>
  Math.max(
    0,
    ...report.requests
      .filter((r) => !kind || r.kind === kind)
      .map((r) => Math.max(r.slowestMs, longestWait(r))),
  );

const inTrouble = (report: Report) =>
  report.requests.flatMap((r) => r.troubles).reduce((sum, t) => sum + t.requests, 0);

/** For how long the kind of request with the most trouble waited or failed. */
const troubleTime = (report: Report) =>
  Math.max(
    0,
    ...report.requests.map((r) => r.troubles.reduce((sum, t) => sum + t.toMs - t.fromMs, 0)),
  );

export type Measure = {
  label: string;
  original: string;
  safer: string;
  /** Whether the safer version is clearly better or worse. */
  change?: "better" | "worse";
};

export function toMeasures(original: Report, safer: Report): Measure[] {
  const ms = (n: number) => (n > 0 ? duration(n) : "–");
  const row = (
    label: string,
    measure: (report: Report) => number,
    write: (n: number) => string,
    difference: number, // a smaller one is only noise
  ): Measure => {
    const [a, b] = [measure(original), measure(safer)];
    const change = a - b >= difference ? "better" : b - a >= difference ? "worse" : undefined;
    return { label, original: write(a), safer: write(b), change };
  };
  return [
    row("Requests in trouble", inTrouble, count, 1),
    row("Slowest write", (r) => slowestRequest(r, "write"), ms, 50),
    row("Slowest read", (r) => slowestRequest(r, "read"), ms, 50),
    row("Time in trouble", troubleTime, (n) => (n > 0 ? duration(n) : "None"), 50),
    // More of these is the price, and not a problem.
    { ...row("Migration time", migrationTime, ms, 100), change: undefined },
    {
      ...row("Statements", (r) => r.statements.filter((s) => s.line > 0).length, count, 1),
      change: undefined,
    },
  ];
}

/** What the change costs, in one sentence. */
export function toPrice(original: Report, safer: Report): string {
  const extra = migrationTime(safer) - migrationTime(original);
  if (Math.abs(extra) < 100) return "Both versions take about the same time.";
  return extra > 0
    ? `The safer version takes ${duration(extra)} longer.`
    : `The safer version is also ${duration(-extra)} faster.`;
}
