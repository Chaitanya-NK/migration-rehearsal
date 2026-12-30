import { useState } from "react";
import type { Rehearsal, Report, SaferVersion } from "@rehearsal/api-client";
import {
  Alert,
  buttonVariants,
  CodeBlock,
  CopyButton,
  DiffViewer,
  LineChart,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@rehearsal/ui";
import { Link } from "react-router";
import { Card } from "@/lib/card";
import { duration } from "@/lib/format";
import { slowestRequest, toAnswers, toMeasures, toPrice } from "./compare";
import { GrowthCard } from "./growth-card";
import { Notes } from "./notes";
import { useRehearsalPath } from "./recording";
import { SaferStatus } from "./safer-card";
import { StatusBadge } from "@/lib/status-badge";
import { useLiveEvents } from "./use-live-events";
import { useReport } from "./use-report";
import { useSafer } from "./use-safer";

type CompareViewProps = { original: Rehearsal; plan: SaferVersion };

/** The original and the safer version, side by side. */
export function CompareView({ original, plan }: CompareViewProps) {
  const { safer } = useSafer(original);
  const before = useReport(original).data;
  const after = useReport(safer).data;

  return (
    <div className="flex flex-col gap-6">
      {safer && before && after ? (
        <Results original={original} safer={safer} before={before} after={after} />
      ) : (
        <SaferStatus original={original} />
      )}
      <div
        className={`grid grid-cols-1 items-start gap-6 ${plan.advice.length > 0 ? "xl:grid-cols-2" : ""}`}
      >
        <Card title="What is different">
          <Notes notes={plan.changes} />
        </Card>
        {plan.advice.length > 0 ? (
          <Card
            title="What you still have to solve"
            description="The safer version does not change this."
          >
            <Notes notes={plan.advice} />
          </Card>
        ) : null}
      </div>
      <Sql name={original.name} before={original.migrationSql} after={plan.sql} />
    </div>
  );
}

type ResultsProps = { original: Rehearsal; safer: Rehearsal; before: Report; after: Report };

function Results({ original, safer, before, after }: ResultsProps) {
  const pathOf = useRehearsalPath();
  const same = before.verdict === after.verdict && after.verdict !== "safe";
  return (
    <>
      <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
        <Summary title="Original" report={before} link={`${pathOf(original.id)}?view=report`} />
        <Summary title="Safer version" report={after} link={pathOf(safer.id)} />
      </div>
      <div className="grid grid-cols-1 items-stretch gap-6 xl:grid-cols-2">
        <Answers original={original.id} safer={safer.id} />
        <Card title="Measurements">
          <Measures before={before} after={after} />
        </Card>
      </div>
      {before.growth && after.growth ? (
        <GrowthCard
          versions={[
            { title: "Original", growth: before.growth },
            { title: "Safer version", growth: after.growth },
          ]}
        />
      ) : null}
      <Alert tone={after.verdict === "safe" ? "info" : "warning"} title={toPrice(before, after)}>
        {after.verdict === "safe"
          ? "Run it outside a transaction. Each statement is then saved on its own, and nobody waits for the next one."
          : same
            ? "It helps, but a part of the problem is still there. See below what you have to solve yourself."
            : "It is better, but not yet safe. Open its report to see why."}
      </Alert>
    </>
  );
}

function Summary({ title, report, link }: { title: string; report: Report; link: string }) {
  const slowest = slowestRequest(report);
  return (
    <section className="flex flex-col gap-3 rounded-2xl border border-border bg-surface p-5">
      <div className="flex items-center justify-between gap-3">
        <h2 className="font-display text-[17px] font-semibold">{title}</h2>
        <StatusBadge status="finished" verdict={report.verdict} />
      </div>
      <div
        className={`font-display text-[40px] leading-11 font-semibold tracking-tight ${slowest >= 200 ? "text-danger" : "text-success"}`}
      >
        {slowest > 0 ? duration(slowest) : "0 ms"}
      </div>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-muted">
          {slowest > 0
            ? "slowest request during the migration"
            : "it was too quick to meet any request"}
        </span>
        <Link to={link} className={buttonVariants({ size: "sm", variant: "ghost" })}>
          Open the report
        </Link>
      </div>
    </section>
  );
}

const nothing = () => {};

function Answers({ original, safer }: { original: string; safer: string }) {
  const [a, b] = [useLiveEvents(original, true, nothing), useLiveEvents(safer, true, nothing)];
  const points = a.over && b.over ? toAnswers(a.events, b.events) : [];
  return (
    <Card title="Answers per second" description="In both runs, the migration starts at 0 s.">
      {points.length > 1 ? (
        <LineChart
          data={points}
          index="time"
          series={[
            { key: "safer", name: "Safer version" },
            { key: "original", name: "Original", color: "var(--kn-danger)" },
          ]}
          curved={false}
          height={290}
        />
      ) : (
        <div className="flex h-[318px] items-center justify-center text-subtle">
          {a.over && b.over ? "There is no recording of the traffic." : "Loading the recordings…"}
        </div>
      )}
    </Card>
  );
}

const looks = { better: "text-success", worse: "text-danger" };

function Measures({ before, after }: { before: Report; after: Report }) {
  return (
    <div className="overflow-x-auto">
      <Table>
        <TableHead>
          <TableRow>
            <TableHeader>Measure</TableHeader>
            <TableHeader className="text-right">Original</TableHeader>
            <TableHeader className="text-right">Safer version</TableHeader>
          </TableRow>
        </TableHead>
        <TableBody>
          {toMeasures(before, after).map(({ label, original, safer, change }) => (
            <TableRow key={label}>
              <TableCell>{label}</TableCell>
              <TableCell className="text-right font-mono whitespace-nowrap">{original}</TableCell>
              <TableCell
                className={`text-right font-mono whitespace-nowrap ${change ? looks[change] : ""}`}
              >
                {safer}
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  );
}

const lines = (text: string) => text.split("\n").length;

function Sql({ name, before, after }: { name: string; before: string; after: string }) {
  // Two columns need a wide screen.
  const [view] = useState<"split" | "unified">(() =>
    window.matchMedia("(min-width: 1024px)").matches ? "split" : "unified",
  );
  return (
    <section className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h2 className="font-display text-[17px] font-semibold">The SQL</h2>
        <CopyButton value={after} label="Copy the safer SQL" />
      </div>
      {/* Comparing takes much longer for long files. */}
      {lines(before) * lines(after) < 1_000_000 ? (
        <DiffViewer
          before={before.trimEnd()}
          after={after.trimEnd()}
          filename={`${name}.sql`}
          view={view}
        />
      ) : (
        <CodeBlock files={{ name: `${name}.sql`, language: "sql", code: after }} />
      )}
    </section>
  );
}
