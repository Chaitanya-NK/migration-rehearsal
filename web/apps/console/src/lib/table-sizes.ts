import type { RehearsalSettings } from "@rehearsal/api-client";
import { count } from "./format";

export type TableSizes = NonNullable<RehearsalSettings["tableSizes"]>;

/**
 * Reads what the query returns: one JSON object. It also takes a list with a name and
 * a number on every line, because some programs copy tables like that.
 */
export function readTableSizes(text: string): TableSizes {
  const found: [string, number][] = [];
  const json = /\{[^{}]*\}/.exec(text)?.[0];
  if (json) {
    // Some programs double the quotes when they copy a cell.
    const object: unknown = JSON.parse(json.includes('""') ? json.replaceAll('""', '"') : json);
    for (const [name, rows] of Object.entries(object as object)) found.push([name, Number(rows)]);
  } else {
    for (const line of text.split("\n")) {
      const [, name, rows] =
        /^[\s|"']*([^|,;\t"']*[^|,;\t"'\s])[\s|,;"']+(\d+)[\s|"']*$/.exec(line) ?? [];
      if (name && rows) found.push([name, Number(rows)]);
    }
  }
  if (found.length === 0) throw new Error("There are no table sizes in this text.");
  const wrong = found.find(([, rows]) => !Number.isSafeInteger(rows) || rows < 0);
  if (wrong) throw new Error(`The size of ${wrong[0]} is not a whole number.`);
  return Object.fromEntries(found.toSorted(([a], [b]) => (a < b ? -1 : 1)));
}

/** "4 tables, the largest is orders with 48,000,000 rows". */
export function describeTableSizes(sizes: TableSizes): string {
  const all = Object.entries(sizes);
  const [name, rows] = all.reduce((largest, next) => (next[1] > largest[1] ? next : largest));
  return all.length === 1
    ? `${name} with ${count(rows)} rows`
    : `${count(all.length)} tables, the largest is ${name} with ${count(rows)} rows`;
}

export const hasSizes = (sizes?: TableSizes) => Object.keys(sizes ?? {}).length > 0;
