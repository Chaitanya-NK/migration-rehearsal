import { useState } from "react";
import type { Growth } from "@rehearsal/api-client";
import { SegmentedControl, StatCard } from "@rehearsal/ui";
import { Card } from "@/lib/card";
import { count, duration } from "@/lib/format";
import { estimate, roughly, sizeChoices } from "./growth";

type GrowthCardProps = { versions: { title?: string; growth: Growth }[] };

/** What the measured times mean for a table as large as the real one. */
export function GrowthCard({ versions }: GrowthCardProps) {
  const first = versions[0]!.growth;
  const { table, rows, smallerRows, realRows = 0 } = first;
  const choices = sizeChoices(first);
  // Start with the real size. If nobody told us, most people come because it is large.
  const [size, setSize] = useState(
    (realRows > rows ? choices[0] : (choices[1] ?? choices[0]))!.value,
  );
  return (
    <Card
      title={
        !table
          ? "On your real table"
          : realRows > rows
            ? `With all your rows in ${table}`
            : `When ${table} grows`
      }
      description={`An estimate from two runs, with ${count(smallerRows)} and ${count(rows)} rows.`}
      aside={
        <SegmentedControl
          aria-label="Rows in your real table"
          options={choices}
          defaultValue={size}
          value={size}
          onValueChange={setSize}
        />
      }
    >
      <div className={`grid grid-cols-1 gap-6 ${versions.length > 1 ? "lg:grid-cols-2" : ""}`}>
        {versions.map(({ title, growth }) => (
          <Version key={title ?? ""} title={title} growth={growth} rows={Number(size)} />
        ))}
      </div>
      <p className="text-xs text-subtle">
        The line between the two runs goes on straight. A table that does not fit in memory is
        slower than that.
      </p>
    </Card>
  );
}

function Version({ title, growth, rows }: { title?: string; growth: Growth; rows: number }) {
  const { blockedMs, migrationMs } = estimate(growth, rows);
  return (
    <div className="flex flex-col gap-3">
      {title ? <h3 className="font-medium">{title}</h3> : null}
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <StatCard
          label="Others cannot write for"
          value={
            <span className={blockedMs >= 1_000 ? "text-danger" : "text-success"}>
              {roughly(blockedMs)}
            </span>
          }
          hint={
            growth.blockedMsPerMillion > 0
              ? `${duration(growth.blockedMs)} in this rehearsal`
              : "it does not depend on the size"
          }
        />
        <StatCard
          label="The migration takes"
          value={roughly(migrationMs)}
          hint={`${duration(growth.migrationMs)} in this rehearsal`}
        />
      </div>
    </div>
  );
}
