import type { RehearsalSettings } from "@rehearsal/api-client";
import { Field, SegmentedControl, Slider, Switch } from "@rehearsal/ui";

export type Conditions = Required<RehearsalSettings>;

/** Where a form starts. The server has the same values, except that we show the estimate. */
export const usualConditions: Conditions = {
  postgresVersion: 17,
  rows: 100_000,
  trafficRate: 200,
  oneTransaction: false,
  safer: true,
  twoSizes: true,
};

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
      <Field label="Rows in each table" hint="Closer to production gives better timings.">
        <SegmentedControl
          aria-label="Rows in each table"
          options={rowOptions}
          defaultValue="100000"
          value={rows}
          onValueChange={(next) => change({ rows: Number(next) })}
        />
      </Field>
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
