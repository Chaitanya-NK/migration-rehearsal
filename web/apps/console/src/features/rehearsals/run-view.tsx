import { useEffect, useState } from "react";
import type { Rehearsal, RehearsalEvent } from "@rehearsal/api-client";
import {
  Alert,
  AreaChart,
  Button,
  DataList,
  LogViewer,
  ProgressSteps,
  Spinner,
  StatCard,
} from "@rehearsal/ui";
import { useQuery } from "@tanstack/react-query";
import { api } from "@/lib/api";
import { Card } from "@/lib/card";
import { count, duration } from "@/lib/format";
import {
  type Fact,
  isStage,
  stageTitle,
  toFacts,
  toLog,
  toSteps,
  toTraffic,
  type TrafficNow,
} from "./live";

type RunViewProps = {
  rehearsal: Rehearsal;
  events: RehearsalEvent[];
  connected: boolean;
  /** There is nothing more to come. */
  over: boolean;
};

/** The steps, the traffic and the log: live during a run, and as a recording after it. */
export function RunView({ rehearsal, events, connected, over }: RunViewProps) {
  // Until somebody chooses a stage, the current one is open, and the log shows everything.
  const [chosen, setChosen] = useState<string | null>();
  const picked = chosen !== undefined && isStage(chosen) ? chosen : null;
  const open = chosen === undefined ? (over ? null : events.at(-1)?.stage) : chosen;

  const ending = !over ? undefined : rehearsal.status === "finished" ? "complete" : "stopped";
  const steps = toSteps(events, ending).map((step) => {
    const facts = isStage(step.id) ? toFacts(events, step.id) : [];
    return facts.length > 0 ? { ...step, content: <Facts facts={facts} /> } : step;
  });
  const traffic = toTraffic(events);
  const waiting = traffic ? traffic.waiting.reads + traffic.waiting.writes : 0;
  const part = traffic?.points.flatMap((p, i) => (p.stage === picked ? i : [])) ?? [];

  return (
    <>
      {connected || over ? null : (
        <Alert tone="warning" title="The connection was lost">
          The rehearsal goes on. Trying to connect again…
        </Alert>
      )}
      {events.length === 0 && rehearsal.status === "queued" ? <Queue /> : null}
      <div className="grid items-start gap-6 xl:grid-cols-[340px_minmax(0,1fr)]">
        <Card
          title="Progress"
          description="Choose a stage to look closer."
          aside={
            <Elapsed since={rehearsal.startedAt ?? events[0]?.at} until={rehearsal.finishedAt} />
          }
        >
          <ProgressSteps steps={steps} openId={open ?? null} onOpenChange={setChosen} />
        </Card>
        <div className="flex min-w-0 flex-col gap-6">
          <Numbers traffic={traffic} waiting={waiting} over={over} />
          <Card
            title="Traffic"
            description={
              waiting > 0 && !over
                ? "Requests are waiting for the migration."
                : "Every second, the requests that got an answer and those that wait."
            }
          >
            {traffic && traffic.points.length > 1 ? (
              <AreaChart
                data={traffic.points}
                index="time"
                series={[
                  { key: "answered", name: "Answered" },
                  { key: "waiting", name: "Waiting", color: "var(--kn-danger)" },
                ]}
                highlight={part.length > 0 ? [part[0]!, part.at(-1)!] : undefined}
                curved={false}
                height={220}
              />
            ) : (
              <div className="flex h-[248px] items-center justify-center text-subtle">
                {over
                  ? "The rehearsal ended before there was any traffic."
                  : "The chart starts together with the traffic."}
              </div>
            )}
          </Card>
          <div className="flex flex-col gap-2">
            {picked ? (
              <div className="flex items-center justify-between gap-3">
                <span className="text-muted">Only the stage “{stageTitle(picked)}”</span>
                <Button variant="ghost" size="sm" onClick={() => setChosen(null)}>
                  Show the whole run
                </Button>
              </div>
            ) : null}
            <LogViewer
              key={picked}
              lines={toLog(picked ? events.filter((e) => e.stage === picked) : events)}
              title="Run log"
              height={260}
            />
          </div>
        </div>
      </div>
    </>
  );
}

function Facts({ facts }: { facts: Fact[] }) {
  return (
    <DataList
      size="sm"
      labelWidth="minmax(64px, max-content)"
      items={facts.map(({ label, value }) => ({
        label,
        value: <span className="font-mono [overflow-wrap:anywhere]">{value}</span>,
      }))}
    />
  );
}

type NumbersProps = { traffic: TrafficNow | null; waiting: number; over: boolean };

function Numbers({ traffic, waiting, over }: NumbersProps) {
  const shown = over ? (traffic?.mostWaiting ?? 0) : waiting;
  const red = (bad: boolean, text: string) => (
    <span className={bad ? "text-danger" : undefined}>{text}</span>
  );
  return (
    <div className="grid grid-cols-2 gap-3 sm:gap-4 lg:grid-cols-3">
      <StatCard
        label={over ? "Most requests waiting" : "Requests waiting now"}
        value={red(shown > 0, traffic ? count(shown) : "–")}
        hint={
          waiting > 0 && !over
            ? `${count(traffic!.waiting.writes)} writes and ${count(traffic!.waiting.reads)} reads`
            : over
              ? "at one moment"
              : "longer than 100 ms"
        }
      />
      <StatCard
        label={over ? "Longest wait" : "Longest wait so far"}
        value={red(
          (traffic?.longestMs ?? 0) >= 1_000,
          traffic?.longestMs ? duration(traffic.longestMs) : "–",
        )}
        hint={waiting > 0 && !over ? "still waiting" : "since the migration started"}
      />
      <StatCard
        className="col-span-2 lg:col-span-1"
        label={over ? "Fewest answers per second" : "Answers per second"}
        value={traffic ? count(over ? traffic.fewestAnswered : traffic.answered) : "–"}
        hint={traffic ? `usually ${count(traffic.usual)}` : over ? "no traffic" : "when it starts"}
      />
    </div>
  );
}

function Elapsed({ since, until }: { since?: string; until?: string }) {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (until) return;
    const timer = setInterval(() => setNow(Date.now()), 1_000);
    return () => clearInterval(timer);
  }, [until]);
  if (!since) return null;
  const seconds = Math.max(
    0,
    Math.floor(((until ? Date.parse(until) : now) - Date.parse(since)) / 1_000),
  );
  return (
    <span className="font-mono text-muted tabular-nums">
      {seconds < 60 ? `${seconds} s` : `${Math.floor(seconds / 60)} m ${seconds % 60} s`}
    </span>
  );
}

/** Explains why nothing happens yet. */
function Queue() {
  const { data } = useQuery({
    queryKey: ["system"],
    queryFn: ({ signal }) => api.systemStatus(signal),
    refetchInterval: 5_000,
  });
  const worker = data?.components.find((c) => c.name === "worker");
  if (worker && worker.state !== "up") {
    return (
      <Alert tone="warning" title="No worker is running">
        This rehearsal starts as soon as there is one. {worker.detail}
      </Alert>
    );
  }
  return (
    <div role="status" className="flex items-center gap-3 text-muted">
      <Spinner size="sm" /> Waiting for its turn. A worker runs one rehearsal at a time.
    </div>
  );
}
