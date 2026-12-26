import { expect, test } from "vitest";
import { ago, duration } from "./format";

test.each([
  [0.34, "0.3 ms"],
  [14.2, "14 ms"],
  [999.4, "999 ms"],
  [999.6, "1.0 s"],
  [8_412, "8.4 s"],
  [59_949, "59.9 s"],
  [59_960, "1 m 0 s"],
  [190_000, "3 m 10 s"],
  [3_600_000, "1 h 0 m"],
  [7_529_000, "2 h 5 m"],
])("%d ms is %s", (ms, text) => expect(duration(ms)).toBe(text));

const now = Date.parse("2026-12-26T12:00:00Z");
test.each([
  ["2026-12-26T11:59:30Z", "now"],
  ["2026-12-26T11:48:00Z", "12 min. ago"],
  ["2026-12-26T09:30:00Z", "2 hr. ago"],
  ["2026-12-25T11:00:00Z", "yesterday"],
  ["2026-12-01T12:00:00Z", "Dec 1"],
])("%s is %s", (iso, text) => expect(ago(iso, now)).toBe(text));
