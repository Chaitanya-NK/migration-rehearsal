import type { RehearsalEvent, RehearsalStage } from "@rehearsal/api-client";
import type { LogLine, ProgressStep } from "@rehearsal/ui";
import { count, duration } from "@/lib/format";

type Stage = { id: RehearsalStage; title: string; badge: string; before: string };

const stages: Stage[] = [
  {
    id: "sandbox",
    title: "Start PostgreSQL",
    badge: "Starting",
    before: "An empty database, without any network",
  },
  {
    id: "data",
    title: "Fill the tables",
    badge: "Filling the tables",
    before: "Invented rows that fit your schema",
  },
  {
    id: "baseline",
    title: "Measure the usual traffic",
    badge: "Measuring",
    before: "How fast is it when nothing else happens?",
  },
  {
    id: "migration",
    title: "Run the migration",
    badge: "Migrating",
    before: "While the traffic goes on",
  },
  {
    id: "recovery",
    title: "Watch it recover",
    badge: "Recovering",
    before: "Until everything is back to normal",
  },
];

/** A retry starts from the beginning, so its first event replaces all the old ones. */
export function addEvent(events: RehearsalEvent[], event: RehearsalEvent): RehearsalEvent[] {
  return event.stage === "sandbox" ? [event] : [...events, event];
}

export const stageBadge = (events: RehearsalEvent[]) =>
  stages.find((s) => s.id === events.at(-1)?.stage)?.badge;

/** How the rehearsal ended. Without it, it still runs. */
export type Ending = "complete" | "stopped";

export function toSteps(events: RehearsalEvent[], ending?: Ending): ProgressStep[] {
  const last = stages.findIndex((s) => s.id === events.at(-1)?.stage);
  const current = ending === "complete" ? stages.length : last;
  return stages.map(({ id, title, before }, i) => {
    if (i > current) {
      return { id, title, description: ending ? "Not reached" : before, done: false };
    }
    if (i === current) {
      const stopped = ending === "stopped";
      return {
        id,
        title,
        description: stopped ? "Stopped here" : now(events, id),
        stopped,
        done: false,
      };
    }
    const start = events.find((e) => e.stage === id);
    const end = events.find((e) => stages.findIndex((s) => s.id === e.stage) > i) ?? events.at(-1);
    return { id, title, description: `Took ${duration(between(start, end))}`, done: true };
  });
}

export const isStage = (id: string | null): id is RehearsalStage => stages.some((s) => s.id === id);
export const stageTitle = (id: RehearsalStage) => stages.find((s) => s.id === id)!.title;

export type Fact = { label: string; value: string };

/** The details of one stage, for whoever wants to look closer. */
export function toFacts(events: RehearsalEvent[], stage: RehearsalStage): Fact[] {
  const own = events.filter((e) => e.stage === stage);
  const seconds = own.flatMap((e) => e.traffic ?? []);
  const slowest = Math.max(0, ...seconds.map((t) => t.slowestMs));
  switch (stage) {
    case "sandbox":
      return [
        { label: "Version", value: /PostgreSQL \d+/.exec(own[0]?.text ?? "")?.[0] ?? "–" },
        { label: "Network", value: "None" },
      ];
    case "data": {
      const rows = new Map<string, string>();
      for (const { text } of own) {
        const [, table, done] = /^Filling (.+): (\d+) of \d+ rows\.$/.exec(text) ?? [];
        if (table) rows.set(table, `${count(Number(done))} rows`);
      }
      return Array.from(rows, ([label, value]) => ({ label, value }));
    }
    case "baseline":
      if (seconds.length === 0) return [];
      return [
        { label: "Per second", value: `${count(average(seconds.map((t) => t.answered)))} answers` },
        { label: "Slowest", value: duration(slowest) },
      ];
    case "migration": {
      const facts = own.flatMap((event) => {
        if (!event.text.startsWith("Running ")) return [];
        const next = events.find((e) => e.id > event.id && e.text) ?? events.at(-1);
        return {
          label: duration(between(event, next)),
          value: event.text.slice("Running ".length),
        };
      });
      const stuck = seconds.flatMap((t) => t.stuck);
      if (stuck.length > 0) {
        facts.push(
          { label: "At most", value: `${count(mostWaiting(seconds))} requests waiting` },
          {
            label: "Longest",
            value: `${duration(Math.max(...stuck.map((s) => s.longestMs)))} of waiting`,
          },
        );
      }
      return facts;
    }
    case "recovery": {
      if (seconds.length === 0) return [];
      const calm = own.find((e) => e.traffic?.stuck.length === 0);
      return [
        {
          label: "Queue empty",
          value: calm ? `after ${duration(between(own[0], calm))}` : "Not yet",
        },
        { label: "Slowest", value: duration(slowest) },
      ];
    }
  }
}

function between(start?: RehearsalEvent, end?: RehearsalEvent) {
  return start && end ? Math.max(0, Date.parse(end.at) - Date.parse(start.at)) : 0;
}

/** The latest news of the current stage. */
function now(events: RehearsalEvent[], stage: RehearsalStage) {
  return events.findLast((e) => e.stage === stage && e.text)?.text;
}

type Second = NonNullable<RehearsalEvent["traffic"]>;

const waitingIn = (second: Second) => sum(second.stuck.map((s) => s.requests));
const mostWaiting = (seconds: Second[]) => Math.max(0, ...seconds.map(waitingIn));

export type TrafficNow = {
  points: { time: string; answered: number; waiting: number; stage: RehearsalStage }[];
  /** The requests that wait at this moment. */
  waiting: { reads: number; writes: number };
  /** The most that waited at any moment. */
  mostWaiting: number;
  /** Since the migration started. */
  longestMs: number;
  answered: number;
  /** The worst second since the migration started. */
  fewestAnswered: number;
  /** Requests per second before the migration. */
  usual: number;
};

/** Sums up the traffic, or returns null when there has not been any. */
export function toTraffic(events: RehearsalEvent[]): TrafficNow | null {
  const seconds = events.filter((e) => e.traffic);
  const latest = seconds.at(-1)?.traffic;
  if (!latest) return null;

  const waitingFor = (kind: "read" | "write") =>
    sum(latest.stuck.filter((s) => s.kind === kind).map((s) => s.requests));
  const baseline = seconds.filter((e) => e.stage === "baseline").map((e) => e.traffic!.answered);
  const since = seconds.filter((e) => e.stage !== "baseline").map((e) => e.traffic!);
  return {
    points: seconds.map(({ traffic, stage }, i) => ({
      time: `${i + 1} s`,
      answered: traffic!.answered,
      waiting: waitingIn(traffic!),
      stage,
    })),
    waiting: { reads: waitingFor("read"), writes: waitingFor("write") },
    mostWaiting: mostWaiting(since),
    longestMs: Math.max(
      0,
      ...since.flatMap((t) => [t.slowestMs, ...t.stuck.map((s) => s.longestMs)]),
    ),
    answered: latest.answered,
    fewestAnswered: Math.min(...(since.length ? since : [latest]).map((t) => t.answered)),
    usual: baseline.length ? average(baseline) : latest.answered,
  };
}

const clock = new Intl.DateTimeFormat("en-GB", { timeStyle: "medium" });

export function toLog(events: RehearsalEvent[]): LogLine[] {
  return events.flatMap(({ at, text, traffic }) => {
    const time = clock.format(new Date(at));
    const lines: LogLine[] = [];
    if (text) lines.push({ time, level: "info", message: text });
    for (const s of traffic?.stuck ?? []) {
      const requests = `${count(s.requests)} ${s.kind}${s.requests === 1 ? "" : "s"}`;
      lines.push({
        time,
        level: "warn",
        message: `${requests} waiting on ${s.table}, longest ${duration(s.longestMs)}`,
      });
    }
    if (traffic?.failed) {
      lines.push({ time, level: "error", message: `${count(traffic.failed)} requests failed` });
    }
    return lines;
  });
}

const average = (numbers: number[]) => Math.round(sum(numbers) / numbers.length);

const sum = (numbers: number[]) => numbers.reduce((total, n) => total + n, 0);
