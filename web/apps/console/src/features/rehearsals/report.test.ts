import type { Report } from "@rehearsal/api-client";
import { expect, test } from "vitest";
import {
  byTrouble,
  describeTrouble,
  type Requests,
  type Statement,
  shortSql,
  toCulprit,
  toEntries,
  toHeadline,
  toMarkedLines,
  toTicks,
  toWindow,
} from "./report";

const statement = (more: Partial<Statement>): Statement => ({
  sql: "SELECT 1",
  line: 1,
  startedMs: 0,
  tookMs: 1,
  queuedMs: 0,
  locks: [],
  waits: [],
  ...more,
});
const requests = (more: Partial<Requests>): Requests => ({
  kind: "write",
  table: "orders",
  usualMs: 5,
  slowestMs: 6,
  failed: 0,
  troubles: [],
  ...more,
});
const waited = {
  kind: "waited",
  fromMs: 10,
  toMs: 5_000,
  requests: 120,
  longestMs: 4_990,
} as const;

const report: Report = {
  verdict: "dangerous",
  findings: [
    { level: "dangerous", statement: 2, text: "This stops reads and writes on orders." },
    { level: "risky", statement: 3, text: "This changes many rows." },
    { level: "note", statement: 2, text: "No lock_timeout is set." },
  ],
  statements: [
    statement({ sql: "BEGIN", line: 0 }),
    statement({
      sql: "ALTER TABLE orders\n  ADD COLUMN paid boolean",
      startedMs: 5,
      locks: [
        {
          table: "orders",
          mode: "ACCESS EXCLUSIVE",
          blocksReads: true,
          blocksWrites: true,
          heldMs: 5_000,
        },
      ],
    }),
    statement({ sql: "UPDATE orders SET paid = true", line: 3, startedMs: 10, tookMs: 4_990 }),
    statement({ sql: "COMMIT", line: 0, startedMs: 5_000 }),
  ],
  requests: [
    requests({ table: "customers" }),
    requests({ troubles: [waited] }),
    requests({ kind: "read", troubles: [waited] }),
  ],
  tables: [],
};

test("the headline names the biggest problem", () => {
  expect(toHeadline(report).title).toBe("Reads and writes on orders had to wait for up to 5.0 s");
  expect(toHeadline({ ...report, findings: report.findings.slice(2) }).title).toBe(
    "This migration is safe to run",
  );
  expect(toHeadline({ ...report, requests: [requests({ failed: 3 })] }).title).toBe(
    "This migration breaks the requests to orders",
  );
  expect(toHeadline({ ...report, requests: [] }).title).toBe(
    "This migration is dangerous on a big table",
  );
  const fails = { level: "dangerous", statement: 0, text: "The migration fails: line 1: oops" };
  expect(toHeadline({ ...report, findings: [fails as Report["findings"][number]] })).toEqual({
    title: "This migration does not work",
    text: "line 1: oops",
  });
});

test("every statement gets the level of its worst finding", () => {
  const entries = toEntries(report);
  expect(entries.map((e) => [e.number, e.level, e.findings.length])).toEqual([
    [2, "dangerous", 2],
    [3, "risky", 1],
  ]);
  expect(toMarkedLines(entries)).toEqual([1, 2, 3]);
});

test("a trouble leads to the statement with the lock, not to the one that was running", () => {
  const [, writes, reads] = report.requests;
  expect(toCulprit(report, writes!, waited)).toBe(2);
  expect(toCulprit(report, reads!, waited)).toBe(2);
  // A lock on another table is innocent.
  expect(toCulprit(report, requests({ table: "customers" }), waited)).toBeUndefined();
  // Queries break after a statement that changed the table, not after the last one.
  expect(toCulprit(report, writes!, { ...waited, kind: "failed" })).toBe(2);
  // Waiting for a row has no table lock.
  const rows = {
    ...report,
    statements: [statement({ waits: [{ table: "orders", for: "a row", longestMs: 900 }] })],
  };
  expect(toCulprit(rows, writes!, waited)).toBe(1);
});

test("the timeline has some room on both sides, and round numbers", () => {
  const window = toWindow(report);
  expect(window.from).toBeCloseTo(-750, -1);
  expect(toTicks(window)).toEqual([0, 1_000, 2_000, 3_000, 4_000, 5_000]);
  expect(toTicks({ from: -3, to: 23 })).toEqual([0, 5, 10, 15, 20]);
});

test("requests with trouble come first", () => {
  const failing = requests({ table: "products", failed: 1 });
  expect(byTrouble([...report.requests, failing]).map((r) => r.table)).toEqual([
    "products",
    "orders",
    "orders",
    "customers",
  ]);
  expect(describeTrouble(waited)).toBe("120 requests waited, up to 5.0 s");
  expect(describeTrouble({ ...waited, kind: "failed", requests: 1 })).toBe("1 request failed");
});

test("shows what a block with retries tries", () => {
  const block =
    "DO $retry$\nBEGIN\n  SET LOCAL lock_timeout = '100ms';\n  FOR attempt IN 1..300 LOOP\n    BEGIN\n" +
    "      ALTER TABLE orders\n        ADD COLUMN note text;\n      EXIT;\n    EXCEPTION WHEN lock_not_available THEN\n";
  expect(shortSql(block)).toBe("ALTER TABLE orders ADD COLUMN note text (with retries)");
  expect(shortSql("SELECT\n  1")).toBe("SELECT 1");
});

test("does not hide a short wait of a safe migration", () => {
  const short = { ...waited, toMs: 110, longestMs: 103 };
  const safe = { ...report, verdict: "safe" as const, findings: [] };
  expect(toHeadline({ ...safe, requests: [requests({ troubles: [short] })] }).text).toBe(
    "The longest wait was 103 ms, which is within your limits.",
  );
  expect(toHeadline({ ...safe, requests: [requests({})] }).text).toMatch(/^Nothing got in the way/);
});
