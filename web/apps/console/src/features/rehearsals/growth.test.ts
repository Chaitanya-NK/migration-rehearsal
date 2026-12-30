import { expect, test } from "vitest";
import { estimate, roughly, sizeChoices, sizeName } from "./growth";

const growth = {
  smallerRows: 20_000,
  rows: 100_000,
  blockedMs: 500,
  migrationMs: 600,
  blockedMsPerMillion: 5_000,
  migrationMsPerMillion: 0,
};

test("follows a straight line from the larger run", () => {
  expect(estimate(growth, 100_000)).toEqual({ blockedMs: 500, migrationMs: 600 });
  expect(estimate(growth, 1_100_000)).toEqual({ blockedMs: 5_500, migrationMs: 600 });
});

test.each([
  [3, "less than 1 s"],
  [8_412, "about 8 s"],
  [190_000, "about 3 m"],
  [7_529_000, "about 2 h"],
])("%d ms is %s", (ms, text) => expect(roughly(ms)).toBe(text));

test("names sizes", () => {
  expect([1e6, 1e8, 1e9].map(sizeName)).toEqual(["1M", "100M", "1B"]);
});

test("offers the real size first", () => {
  const labels = (realRows?: number) => sizeChoices({ ...growth, realRows }).map((c) => c.label);
  expect(labels()).toEqual(["1M", "10M", "100M", "1B"]);
  expect(labels(48_201_330)).toEqual(["48.2M", "100M", "1B"]);
  expect(labels(50_000)).toEqual(["1M", "10M", "100M", "1B"]);
});
