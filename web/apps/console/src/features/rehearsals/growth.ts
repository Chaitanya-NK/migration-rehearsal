import type { Growth } from "@rehearsal/api-client";
import { duration } from "@/lib/format";

const million = 1_000_000;

export const sizes = [1, 10, 100, 1_000].map((n) => n * million);

/** "1M", "100M" or "1B". */
export const sizeName = (rows: number) =>
  rows >= 1_000 * million ? `${rows / million / 1_000}B` : `${rows / million}M`;

const short = new Intl.NumberFormat("en", { notation: "compact", maximumFractionDigits: 1 });

/** The sizes to choose from. The real one comes first, if it is larger than the rehearsal. */
export function sizeChoices({ rows, realRows = 0 }: Growth) {
  const larger = sizes
    .filter((n) => n > Math.max(rows, realRows))
    .map((n) => ({ value: String(n), label: sizeName(n) }));
  return realRows > rows
    ? [{ value: String(realRows), label: short.format(realRows) }, ...larger]
    : larger;
}

/** How long it would take with more rows. Both times grow in a straight line. */
export function estimate(growth: Growth, rows: number) {
  const more = Math.max(0, rows - growth.rows) / million;
  return {
    blockedMs: growth.blockedMs + more * growth.blockedMsPerMillion,
    migrationMs: growth.migrationMs + more * growth.migrationMsPerMillion,
  };
}

/** An estimate must not look exact, so this leaves out the small part. */
export function roughly(ms: number): string {
  if (ms < 1_000) return "less than 1 s";
  const [first, unit] = duration(ms).split(" ");
  return `about ${Math.round(Number(first))} ${unit}`;
}
