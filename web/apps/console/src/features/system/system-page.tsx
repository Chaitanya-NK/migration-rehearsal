import { type ReactNode, useState } from "react";
import type { ComponentState, SystemComponent, SystemStatus } from "@rehearsal/api-client";
import {
  Alert,
  Badge,
  type BadgeProps,
  Button,
  CpuIcon,
  DatabaseIcon,
  LoadingOverlay,
  ServerIcon,
  Spinner,
} from "@rehearsal/ui";
import { useQuery } from "@tanstack/react-query";
import { api } from "@/lib/api";
import { Page } from "@/lib/page";

const states: Record<ComponentState, { label: string; variant: BadgeProps["variant"] }> = {
  up: { label: "Working", variant: "success" },
  degraded: { label: "Unknown", variant: "warning" },
  down: { label: "Down", variant: "danger" },
};

const parts: Record<SystemComponent["name"], { label: string; icon: ReactNode }> = {
  api: { label: "API", icon: <ServerIcon size={18} /> },
  database: { label: "Database", icon: <DatabaseIcon size={18} /> },
  worker: { label: "Worker", icon: <CpuIcon size={18} /> },
};

const summaries = {
  up: { tone: "success", title: "Everything is working" },
  degraded: { tone: "warning", title: "Part of the service needs attention" },
  down: { tone: "danger", title: "The service is down" },
} as const;

const time = new Intl.DateTimeFormat(undefined, { timeStyle: "medium" });

// The API answers in milliseconds, so the overlay stays long enough to be seen.
const minimumCheckMs = 500;

/** "v0.2.0 (build 7, commit 0123456)"; a local build has only its version. */
function release(status: SystemStatus): string {
  const parts = [
    status.build ? `build ${status.build}` : null,
    status.commit ? `commit ${status.commit.slice(0, 7)}` : null,
  ].filter(Boolean);
  return parts.length ? `${status.version} (${parts.join(", ")})` : status.version;
}

export function SystemPage() {
  const [checking, setChecking] = useState(false);
  const { data, error, isPending, refetch } = useQuery({
    queryKey: ["system"],
    queryFn: ({ signal }) => api.systemStatus(signal),
    refetchInterval: 5_000,
  });

  // Only a click shows the overlay. The automatic checks stay quiet.
  const checkNow = async () => {
    setChecking(true);
    await Promise.all([refetch(), new Promise((done) => setTimeout(done, minimumCheckMs))]);
    setChecking(false);
  };

  return (
    <Page
      title="System status"
      description="Checked every 5 seconds while this page is open."
      actions={
        <Button variant="outline" disabled={checking} onClick={() => void checkNow()}>
          Check now
        </Button>
      }
    >
      <LoadingOverlay visible={checking} label="Checking" className="rounded-2xl">
        <div className="flex flex-col gap-6">
          {error ? (
            <Alert tone="danger" title="The API is not answering">
              {data
                ? "The details below are from the last successful check."
                : "Check that the API is running."}
            </Alert>
          ) : null}
          {isPending ? (
            <div className="flex items-center gap-3 text-muted" role="status">
              <Spinner size="sm" /> Checking…
            </div>
          ) : null}
          {data ? (
            <>
              {error ? null : (
                <Alert {...summaries[data.state]}>
                  Version {release(data)}, checked at {time.format(new Date(data.checkedAt))}
                </Alert>
              )}
              <ul className="grid gap-4 md:grid-cols-3" aria-label="Components">
                {data.components.map((c) => (
                  <li
                    key={c.name}
                    className="flex flex-col gap-3 rounded-2xl border border-border bg-surface p-5"
                  >
                    <div className="flex items-center gap-2.5">
                      <span className="text-muted">{parts[c.name].icon}</span>
                      <h2 className="font-display text-[17px] font-semibold">
                        {parts[c.name].label}
                      </h2>
                      <Badge className="ml-auto" dot variant={states[c.state].variant}>
                        {states[c.state].label}
                      </Badge>
                    </div>
                    <p className="text-muted">{c.detail}</p>
                    {c.lastSeenAt ? (
                      <p className="font-mono text-xs text-subtle">
                        Last seen {time.format(new Date(c.lastSeenAt))}
                      </p>
                    ) : null}
                  </li>
                ))}
              </ul>
            </>
          ) : null}
        </div>
      </LoadingOverlay>
    </Page>
  );
}
