import type { RehearsalEvent, RehearsalStage, Report } from "@rehearsal/api-client";
import { expect, test } from "vitest";
import { toAnswers, toMeasures, toPrice } from "./compare";

const event = (second: number, stage: RehearsalStage, answered?: number): RehearsalEvent => ({
  id: second,
  at: new Date(Date.UTC(2026, 11, 26, 10, 0, second)).toISOString(),
  stage,
  text: "",
  traffic: answered === undefined ? undefined : { answered, failed: 0, slowestMs: 1, stuck: [] },
});

test("puts both runs on one clock, where the migration starts at 0", () => {
  const original = [event(4, "baseline", 200), event(5, "migration"), event(6, "migration", 0)];
  const safer = [
    event(19, "baseline", 199),
    event(20, "migration"),
    event(21, "migration", 198),
    event(22, "recovery", 201),
  ];
  expect(toAnswers(original, safer)).toEqual([
    { time: "-1 s", original: 200, safer: 199 },
    { time: "1 s", original: 0, safer: 198 },
    { time: "2 s", safer: 201 }, // the original had already ended
  ]);
  expect(toAnswers([event(1, "sandbox")], [])).toEqual([]);
});

const report = (tookMs: number, slowestMs: number): Report => ({
  verdict: "safe",
  findings: [],
  tables: [],
  statements: [{ sql: "x", line: 1, startedMs: 0, tookMs, queuedMs: 0, locks: [], waits: [] }],
  requests: [{ kind: "write", table: "a", usualMs: 1, slowestMs, failed: 0, troubles: [] }],
});

test("says what is better, and ignores noise", () => {
  const change = (a: number, b: number) =>
    toMeasures(report(1, a), report(1, b)).find((m) => m.label === "Slowest write")!.change;
  expect(change(4_000, 3)).toBe("better");
  expect(change(3, 400)).toBe("worse");
  expect(change(9, 2)).toBeUndefined();
});

test("says what it costs", () => {
  expect(toPrice(report(1_000, 0), report(6_000, 0))).toBe("The safer version takes 5.0 s longer.");
  expect(toPrice(report(3_000, 0), report(1_000, 0))).toContain("also 2.0 s faster");
  expect(toPrice(report(20, 0), report(60, 0))).toContain("about the same");
});
