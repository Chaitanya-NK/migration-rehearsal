import type { Rehearsal, SaferVersion } from "@rehearsal/api-client";
import { Alert, Button, buttonVariants } from "@rehearsal/ui";
import { Link } from "react-router";
import { Card } from "@/lib/card";
import { duration } from "@/lib/format";
import { Notes } from "./notes";
import { isActive } from "@/lib/status-badge";
import { useSafer } from "./use-safer";

type SaferCardProps = { original: Rehearsal; plan: SaferVersion; onCompare: () => void };
type SaferStatusProps = { original: Rehearsal; onCompare?: () => void };

/** Under the verdict: what to do instead, or how far the safer version is. */
export function SaferCard({ original, plan, onCompare }: SaferCardProps) {
  if (!plan.sql) {
    return (
      <Card title="What you can do" description="No other SQL alone can make this one safe.">
        <Notes notes={plan.advice} />
      </Card>
    );
  }
  return <SaferStatus original={original} onCompare={onCompare} />;
}

/** One line about the safer version, with the next step. */
export function SaferStatus({ original, onCompare }: SaferStatusProps) {
  const { safer, isLoading, start } = useSafer(original);
  if (isLoading) return null;
  const compare = onCompare ? (
    <Button size="sm" onClick={onCompare}>
      Compare
    </Button>
  ) : undefined;

  if (safer && isActive(safer.status)) {
    return (
      <Alert
        tone="info"
        title={
          safer.status === "queued"
            ? "The safer version is next"
            : "The safer version is being rehearsed"
        }
        action={
          <Link
            to={`/rehearsals/${safer.id}`}
            className={buttonVariants({ size: "sm", variant: "outline" })}
          >
            Watch it live
          </Link>
        }
      >
        It meets the same data and the same traffic. The result appears here.
      </Alert>
    );
  }
  if (safer?.verdict) {
    const { verdict, longestWaitMs } = safer;
    const waits = `Its slowest request took ${duration(longestWaitMs)}, instead of ${duration(original.longestWaitMs)}.`;
    return (
      <Alert
        tone={verdict === "safe" ? "success" : "warning"}
        title={
          verdict === "safe"
            ? "We found a safer version, and it is safe to run"
            : `We found a safer version, but it is still ${verdict}`
        }
        action={compare}
      >
        {longestWaitMs > 0 && original.longestWaitMs > 0 ? waits : "Look at both side by side."}
      </Alert>
    );
  }
  return (
    <Alert
      tone={start.error ? "danger" : "info"}
      title={
        start.error
          ? "The safer version could not be started"
          : safer
            ? "The safer version has no result"
            : "We wrote a safer version"
      }
      action={
        <Button size="sm" disabled={start.isPending} onClick={() => start.mutate()}>
          {start.isPending ? "Starting…" : safer ? "Try again" : "Rehearse it"}
        </Button>
      }
    >
      {start.error?.message ??
        safer?.problem ??
        (safer ? "Its rehearsal was cancelled." : "Rehearse it, to be sure that it is better.")}
    </Alert>
  );
}
