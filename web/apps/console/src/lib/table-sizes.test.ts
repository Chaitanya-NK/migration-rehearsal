import { expect, test } from "vitest";
import { describeTableSizes, readTableSizes } from "./table-sizes";

const sizes = { "billing.invoices": 12, customers: 1_204, "my orders": 48_000_000 };

test.each([
  ["psql -At", '{ "my orders" : 48000000, "customers" : 1204, "billing.invoices" : 12 }'],
  [
    "psql",
    '  json_object_agg  \n-------\n { "my orders" : 48000000, "customers" : 1204, "billing.invoices" : 12 }\n(1 row)\n',
  ],
  ["a cell", '"{""my orders"": 48000000, ""customers"": 1204, ""billing.invoices"": 12}"'],
  [
    "lines",
    " name | rows \n---+---\n my orders | 48000000\n customers | 1204\n billing.invoices | 12\n(3 rows)",
  ],
  ["CSV", 'name,rows\n"my orders",48000000\ncustomers,1204\nbilling.invoices,12'],
])("reads the result of %s", (_, text) => expect(readTableSizes(text)).toEqual(sizes));

test.each([
  ["hello", "no table sizes"],
  ['{ "orders": 1.5 }', "The size of orders"],
])("refuses %s", (text, why) => expect(() => readTableSizes(text)).toThrow(why));

test("names the largest", () => {
  expect(describeTableSizes(sizes)).toBe("3 tables, the largest is my orders with 48,000,000 rows");
});
