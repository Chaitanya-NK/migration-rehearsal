import type { Rehearsal } from "@rehearsal/api-client";
import { Alert } from "@rehearsal/ui";
import { useQuery } from "@tanstack/react-query";
import { api } from "@/lib/api";
import { Card } from "@/lib/card";

/** How the rehearsal ended. The full report will replace the findings. */
export function Result({ rehearsal }: { rehearsal: Rehearsal }) {
  const { data: report, error } = useQuery({
    queryKey: ["report", rehearsal.id],
    queryFn: ({ signal }) => api.report(rehearsal.id, signal),
    enabled: rehearsal.status === "finished",
    staleTime: Infinity, // a report never changes
  });

  if (rehearsal.status !== "finished") return <NoReport rehearsal={rehearsal} />;
  if (error) {
    return (
      <Alert tone="danger" title="The report could not be loaded">
        {error.message}
      </Alert>
    );
  }
  if (!report) return null;
  return (
    <Card title="Findings">
      {report.findings.length === 0 ? (
        <p className="text-muted">Nothing got in the way of the traffic.</p>
      ) : (
        <ul className="flex flex-col gap-4">
          {report.findings.map((finding, i) => (
            <li key={i} className="flex flex-col gap-1">
              <span className="font-mono text-[13px]">
                {report.statements[finding.statement - 1]?.sql ?? "The whole migration"}
              </span>
              <span className="text-muted">{finding.text}</span>
            </li>
          ))}
        </ul>
      )}
    </Card>
  );
}

/** Says why a rehearsal that is over has no report. */
export function NoReport({ rehearsal }: { rehearsal: Rehearsal }) {
  if (rehearsal.status === "cancelled") {
    return (
      <Alert tone="info" title="This rehearsal was cancelled" className="w-full">
        Its throwaway database is gone, and there is no verdict.
      </Alert>
    );
  }
  return (
    <Alert tone="danger" title="This rehearsal has no result" className="w-full">
      {rehearsal.problem}
    </Alert>
  );
}
