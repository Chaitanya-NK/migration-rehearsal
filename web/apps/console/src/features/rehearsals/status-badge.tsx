import type { RehearsalStatus, Verdict } from "@rehearsal/api-client";
import { Badge, type BadgeProps } from "@rehearsal/ui";

type Look = { label: string; variant: BadgeProps["variant"]; dot: BadgeProps["dot"] };

const verdicts: Record<Verdict, Look> = {
  dangerous: { label: "Dangerous", variant: "danger", dot: true },
  risky: { label: "Risky", variant: "warning", dot: true },
  safe: { label: "Safe", variant: "success", dot: true },
};

const statuses: Record<RehearsalStatus, Look> = {
  queued: { label: "Waiting", variant: "neutral", dot: true },
  running: { label: "Running", variant: "soft", dot: "pulse" },
  finished: { label: "Finished", variant: "neutral", dot: true },
  failed: { label: "Failed", variant: "neutral", dot: true },
  cancelled: { label: "Cancelled", variant: "neutral", dot: true },
};

/** Shows the verdict, or how far the rehearsal is when there is none yet. */
export function StatusBadge(props: { status: RehearsalStatus; verdict?: Verdict }) {
  const { label, ...look } = props.verdict ? verdicts[props.verdict] : statuses[props.status];
  return <Badge {...look}>{label}</Badge>;
}

export const isActive = (status: RehearsalStatus) => status === "queued" || status === "running";
