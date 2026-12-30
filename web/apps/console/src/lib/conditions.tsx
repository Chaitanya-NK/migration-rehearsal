import type { RehearsalSettings } from "@rehearsal/api-client";
import { Field, NumberInput, SegmentedControl, Slider, Switch } from "@rehearsal/ui";
import { hasSizes } from "./table-sizes";
import { TableSizesField } from "./table-sizes-field";

export type Conditions = Required<RehearsalSettings>;

/** Where a form starts. The server has the same values, except that we show the estimate. */
export const usualConditions: Conditions = {
  postgresVersion: 17,
  rows: 100_000,
  trafficRate: 200,
  oneTransaction: false,
  safer: true,
  twoSizes: true,
  riskyMs: 200,
  dangerousMs: 1_000,
  slowQuerySeconds: 0,
  tableSizes: {},
};

/** Whether two forms hold the same. */
export function sameConditions(a: Conditions, b: Conditions): boolean {
  const { tableSizes: x, ...others } = a;
  const { tableSizes: y } = b;
  const names = Object.keys(x);
  return (
    (Object.keys(others) as (keyof typeof others)[]).every((key) => a[key] === b[key]) &&
    names.length === Object.keys(y).length &&
    names.every((name) => x[name] === y[name])
  );
}

export const toConditions = (settings?: RehearsalSettings): Conditions => ({
  ...usualConditions,
  ...settings,
});

const rowChoices = [
  { value: "10000", label: "10K" },
  { value: "100000", label: "100K" },
  { value: "1000000", label: "1M" },
  { value: "5000000", label: "5M" },
];
const slowChoices = [0, 5, 10, 20].map((n) => ({ value: String(n), label: n ? `${n} s` : "None" }));
const versions = ["14", "15", "16", "17"].map((v) => ({ value: v, label: v }));

type ConditionFieldsProps = { value: Conditions; onChange: (value: Conditions) => void };

/** The sandbox and the traffic, for one rehearsal or for a whole project. */
export function ConditionFields({ value, onChange }: ConditionFieldsProps) {
  const change = (part: Partial<Conditions>) => onChange({ ...value, ...part });
  // An earlier rehearsal can have a number that is not one of our choices.
  const rows = String(value.rows);
  const rowOptions = rowChoices.some((c) => c.value === rows)
    ? rowChoices
    : [{ value: rows, label: value.rows.toLocaleString("en") }, ...rowChoices];

  const sized = hasSizes(value.tableSizes);
  const slow = String(value.slowQuerySeconds);
  const slowOptions = slowChoices.some((c) => c.value === slow)
    ? slowChoices
    : [...slowChoices, { value: slow, label: `${slow} s` }];

  return (
    <>
      <Field label="PostgreSQL version">
        <SegmentedControl
          aria-label="PostgreSQL version"
          options={versions}
          defaultValue="17"
          value={String(value.postgresVersion)}
          onValueChange={(version) => change({ postgresVersion: Number(version) })}
        />
      </Field>
      <Field
        label={sized ? "Most rows in a table" : "Rows in each table"}
        hint={
          sized
            ? "Smaller tables get their real size. We estimate the time for larger ones."
            : "Closer to production gives better timings."
        }
      >
        <SegmentedControl
          aria-label={sized ? "Most rows in a table" : "Rows in each table"}
          options={rowOptions}
          defaultValue="100000"
          value={rows}
          onValueChange={(next) => change({ rows: Number(next) })}
        />
      </Field>
      <TableSizesField
        value={value.tableSizes}
        onChange={(tableSizes) =>
          // Without the second size, there is no estimate for the real one.
          change(hasSizes(tableSizes) ? { tableSizes, twoSizes: true } : { tableSizes })
        }
      />
      <Field label="Requests per second" hint="Half of them read, and half of them write.">
        <Slider
          aria-label="Requests per second"
          min={20}
          max={1000}
          step={20}
          value={[value.trafficRate]}
          onValueChange={([rate]) => change({ trafficRate: rate ?? value.trafficRate })}
          showValue
          className="mb-1"
        />
      </Field>
      <Field
        label="A slow query at the same time"
        hint="Somebody runs a report when the migration starts. Even a quick change can then stop everyone."
      >
        <SegmentedControl
          aria-label="A slow query at the same time"
          options={slowOptions}
          defaultValue="0"
          value={slow}
          onValueChange={(next) => change({ slowQuerySeconds: Number(next) })}
        />
      </Field>
      <div className="flex flex-col gap-4 border-t border-border pt-4">
        <Switch
          label="Run in one transaction"
          description="Many migration tools do this. Every lock then lasts until the end."
          checked={value.oneTransaction}
          onCheckedChange={(oneTransaction) => change({ oneTransaction })}
        />
        <Switch
          label="Rehearse a safer version"
          description="If this one is not safe, we write a safer version and run it on a fresh copy."
          checked={value.safer}
          onCheckedChange={(safer) => change({ safer })}
        />
        <Switch
          label="Repeat at two table sizes"
          description="Shows how the wait grows with your data. It takes a little longer."
          checked={value.twoSizes}
          onCheckedChange={(twoSizes) => change({ twoSizes })}
        />
      </div>
    </>
  );
}

/** How long others may wait before a verdict gets worse. */
export function LimitFields({ value, onChange }: ConditionFieldsProps) {
  return (
    <div className="flex flex-col gap-4">
      <p className="text-xs text-subtle">
        How long others may wait. A migration that fails, or that locks a table while it reads all
        of it, is always Dangerous.
      </p>
      <Limit
        label="Risky from"
        step={50}
        value={value.riskyMs}
        onChange={(riskyMs) => onChange({ ...value, riskyMs })}
      />
      <Limit
        label="Dangerous from"
        step={100}
        value={value.dangerousMs}
        onChange={(dangerousMs) => onChange({ ...value, dangerousMs })}
      />
    </div>
  );
}

type LimitProps = {
  label: string;
  step: number;
  value: number;
  onChange: (value: number) => void;
};

function Limit({ label, step, value, onChange }: LimitProps) {
  return (
    <div className="flex items-center justify-between gap-3">
      <span className="text-sm">
        {label} <span className="text-subtle">(ms)</span>
      </span>
      {/* The field corrects every key at once, so a higher minimum would spoil typing. */}
      <NumberInput
        aria-label={`${label}, in milliseconds`}
        min={0}
        max={600_000}
        step={step}
        value={value}
        onValueChange={onChange}
        className="[&_input]:w-20 [&_input]:text-sm"
      />
    </div>
  );
}
