import type { RehearsalEvent } from "@rehearsal/api-client";
import { expect, test } from "vitest";
import { addEvent, stageBadge, toFacts, toLog, toSteps, toTraffic } from "./live";

let id = 0;
const at = (second: number) => new Date(Date.UTC(2026, 11, 26, 10, 0, second)).toISOString();
const say = (second: number, stage: RehearsalEvent["stage"], text: string): RehearsalEvent => ({
  id: ++id,
  at: at(second),
  stage,
  text,
});
const second = (
  s: number,
  stage: RehearsalEvent["stage"],
  traffic: Partial<RehearsalEvent["traffic"]>,
): RehearsalEvent => ({
  ...say(s, stage, ""),
  traffic: { answered: 200, failed: 0, slowestMs: 3, stuck: [], ...traffic },
});

const events = [
  say(0, "sandbox", "Starting PostgreSQL 17 in a sandbox."),
  say(2, "data", "Loading the schema."),
  say(9, "baseline", "Sending 200 requests per second."),
  second(10, "baseline", { answered: 198, slowestMs: 90 }),
  second(11, "baseline", { answered: 202 }),
  say(12, "migration", "Running CREATE INDEX"),
  second(13, "migration", {
    answered: 150,
    failed: 2,
    stuck: [
      { kind: "write", table: "orders", requests: 41, longestMs: 1_900 },
      { kind: "read", table: "orders", requests: 1, longestMs: 120 },
    ],
  }),
];

test("the steps say what happened, what happens and what comes", () => {
  expect(toSteps(events).map((s) => [s.done, s.description])).toEqual([
    [true, "Took 2.0 s"],
    [true, "Took 7.0 s"],
    [true, "Took 3.0 s"],
    [false, "Running CREATE INDEX"],
    [false, "Until everything is back to normal"],
  ]);
  expect(stageBadge(events)).toBe("Migrating");
  expect(toSteps([]).every((s) => !s.done)).toBe(true);
  expect(stageBadge([])).toBeUndefined();
  expect(toSteps(events, "complete").every((s) => s.done)).toBe(true);
  expect(
    toSteps(events, "stopped")
      .slice(3)
      .map((s) => [s.stopped ?? false, s.description]),
  ).toEqual([
    [true, "Stopped here"],
    [false, "Not reached"],
  ]);
});

test("the traffic compares now with before the migration", () => {
  expect(toTraffic(events)).toEqual({
    points: [
      { time: "1 s", answered: 198, waiting: 0, stage: "baseline" },
      { time: "2 s", answered: 202, waiting: 0, stage: "baseline" },
      { time: "3 s", answered: 150, waiting: 42, stage: "migration" },
    ],
    waiting: { reads: 1, writes: 41 },
    mostWaiting: 42,
    longestMs: 1_900, // the slow start before the migration does not count
    answered: 150,
    fewestAnswered: 150,
    usual: 200,
  });
  expect(toTraffic(events.slice(0, 3))).toBeNull();
});

test("the log warns about waiting and failing requests", () => {
  expect(
    toLog(events)
      .slice(-4)
      .map((l) => `${l.level}: ${l.message}`),
  ).toEqual([
    "info: Running CREATE INDEX",
    "warn: 41 writes waiting on orders, longest 1.9 s",
    "warn: 1 read waiting on orders, longest 120 ms",
    "error: 2 requests failed",
  ]);
});

test("a retry starts with an empty page", () => {
  const again = say(60, "sandbox", "Starting PostgreSQL 17 in a sandbox.");
  expect(addEvent(events, again)).toEqual([again]);
  expect(addEvent([again], events[1]!)).toHaveLength(2);
});

test("every stage has its own details", () => {
  const whole = [
    ...events.slice(0, 2),
    say(3, "data", "Filling orders: 100000 of 200000 rows."),
    say(5, "data", "Filling orders: 200000 of 200000 rows."),
    ...events.slice(2),
    say(14, "recovery", "The migration has ended."),
    second(15, "recovery", {
      stuck: [{ kind: "read", table: "orders", requests: 1, longestMs: 150 }],
    }),
    second(16, "recovery", { slowestMs: 2_100 }),
  ].map((event, i) => ({ ...event, id: i }));
  const facts = (stage: RehearsalEvent["stage"]) =>
    toFacts(whole, stage).map((f) => `${f.label}: ${f.value}`);
  expect(facts("sandbox")).toEqual(["Version: PostgreSQL 17", "Network: None"]);
  expect(facts("data")).toEqual(["orders: 200,000 rows"]);
  expect(facts("baseline")).toEqual(["Per second: 200 answers", "Slowest: 90 ms"]);
  expect(facts("migration")).toEqual([
    "2.0 s: CREATE INDEX",
    "At most: 42 requests waiting",
    "Longest: 1.9 s of waiting",
  ]);
  expect(facts("recovery")).toEqual(["Queue empty: after 2.0 s", "Slowest: 2.1 s"]);
});
