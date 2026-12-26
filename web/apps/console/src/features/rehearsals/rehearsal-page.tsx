import { Alert, Button, buttonVariants, EmptyState, RepeatIcon, Spinner } from "@rehearsal/ui";
import { ApiError } from "@rehearsal/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useParams } from "react-router";
import { api } from "@/lib/api";
import { Card } from "@/lib/card";
import { ago, count, exactTime } from "@/lib/format";
import { Page } from "@/lib/page";
import { isActive, StatusBadge } from "./status-badge";

const parents = [{ label: "Rehearsals", href: "/" }];

/** One rehearsal. The live view and the full report will replace the middle part. */
export function RehearsalPage() {
  const { id = "" } = useParams();
  const queryClient = useQueryClient();
  const { data, error } = useQuery({
    queryKey: ["rehearsal", id],
    queryFn: ({ signal }) => api.rehearsal(id, signal),
    refetchInterval: ({ state }) => (state.data && isActive(state.data.status) ? 1_000 : false),
  });
  const report = useQuery({
    queryKey: ["report", id],
    queryFn: ({ signal }) => api.report(id, signal),
    enabled: data?.status === "finished",
    staleTime: Infinity, // a report never changes
  });
  const cancel = useMutation({
    mutationFn: () => api.cancelRehearsal(id),
    onSuccess: (cancelled) => queryClient.setQueryData(["rehearsal", id], cancelled),
  });

  if (error && !data) {
    const missing = error instanceof ApiError && [400, 404].includes(error.status);
    return (
      <EmptyState
        title={missing ? "There is no such rehearsal" : "The rehearsal could not be loaded"}
        description={missing ? "The link may be old." : error.message}
        actions={
          <Link to="/" className={buttonVariants()}>
            Go to rehearsals
          </Link>
        }
      />
    );
  }
  if (!data) {
    return (
      <div className="flex items-center gap-3 text-muted" role="status">
        <Spinner size="sm" /> Loading…
      </div>
    );
  }

  const { settings } = data;
  return (
    <Page
      title={data.name}
      parents={parents}
      description={
        <span className="flex flex-wrap items-center gap-2">
          <StatusBadge status={data.status} verdict={data.verdict} />
          <span title={exactTime(data.createdAt)}>
            {`PostgreSQL ${settings.postgresVersion}, ${count(settings.rows ?? 0)} rows in each table, ${ago(data.createdAt)}`}
          </span>
        </span>
      }
      actions={
        isActive(data.status) ? (
          <Button variant="destructive" disabled={cancel.isPending} onClick={() => cancel.mutate()}>
            Cancel run
          </Button>
        ) : (
          <Link
            to={`/rehearsals/new?from=${data.id}`}
            className={buttonVariants({ variant: "outline" })}
          >
            <RepeatIcon size={16} />
            Run again
          </Link>
        )
      }
    >
      {isActive(data.status) ? (
        <div className="flex items-center gap-3 text-muted" role="status">
          <Spinner size="sm" />
          {data.status === "queued" ? "Waiting for a worker…" : "Running…"}
        </div>
      ) : null}
      {data.status === "cancelled" ? (
        <Alert tone="info" title="This rehearsal was cancelled">
          Its throwaway database is gone, and there is no verdict.
        </Alert>
      ) : null}
      {data.problem ? (
        <Alert tone="danger" title="This rehearsal has no result">
          {data.problem}
        </Alert>
      ) : null}
      {cancel.error ? (
        <Alert tone="danger" title="It could not be cancelled">
          {cancel.error.message}
        </Alert>
      ) : null}
      {report.data ? (
        <Card title="Findings">
          {report.data.findings.length === 0 ? (
            <p className="text-muted">Nothing got in the way of the traffic.</p>
          ) : (
            <ul className="flex flex-col gap-4">
              {report.data.findings.map((finding, i) => (
                <li key={i} className="flex flex-col gap-1">
                  <span className="font-mono text-[13px]">
                    {report.data.statements[finding.statement - 1]?.sql ?? "The whole migration"}
                  </span>
                  <span className="text-muted">{finding.text}</span>
                </li>
              ))}
            </ul>
          )}
        </Card>
      ) : null}
    </Page>
  );
}
