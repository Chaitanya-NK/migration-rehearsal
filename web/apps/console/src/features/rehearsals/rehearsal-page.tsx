import { type ReactNode, useState } from "react";
import { ApiError, type Rehearsal } from "@rehearsal/api-client";
import {
  Alert,
  Badge,
  Button,
  buttonVariants,
  EmptyState,
  GitPullRequestIcon,
  RepeatIcon,
  SegmentedControl,
  Spinner,
} from "@rehearsal/ui";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useParams, useSearchParams } from "react-router";
import { api } from "@/lib/api";
import { ago, count, duration, exactTime } from "@/lib/format";
import { Page } from "@/lib/page";
import { CancelButton } from "./cancel-button";
import { CompareView } from "./compare-view";
import { stageBadge } from "./live";
import { NoReport, ReportView } from "./report-view";
import { RunView } from "./run-view";
import { isActive, StatusBadge } from "@/lib/status-badge";
import { hasSizes } from "@/lib/table-sizes";
import { ForMembers } from "@/lib/use-me";
import { useIsSample, useRehearsalPath } from "./recording";
import { useLiveEvents } from "./use-live-events";
import { useReport } from "./use-report";

/** One rehearsal: its run, live or recorded, and its report. The ID is usually in the address. */
export function RehearsalPage({ id: given }: { id?: string }) {
  const { id: wanted = "" } = useParams();
  const id = given ?? wanted;
  const { data, error } = useQuery({
    queryKey: ["rehearsal", id],
    queryFn: ({ signal }) => api.rehearsal(id, signal),
    // The live events say when it ends. This is for the case that they do not arrive.
    refetchInterval: ({ state }) => (state.data && isActive(state.data.status) ? 10_000 : false),
  });

  // The key gives another rehearsal a fresh start.
  if (data) return <Loaded key={id} rehearsal={data} />;
  if (!error) return null; // the page transition shows a spinner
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

const report = { value: "report", label: "Report" };
const run = { value: "run", label: "Run" };
const compare = { value: "compare", label: "Compare" };

function Loaded({ rehearsal }: { rehearsal: Rehearsal }) {
  const { id, status, verdict, saferOf } = rehearsal;
  const pathOf = useRehearsalPath();
  const active = isActive(status);
  // Somebody who watched the run stays there when it ends. Others want the report.
  const [watched] = useState(active);
  const [params, setParams] = useSearchParams();
  const view = active ? "run" : (params.get("view") ?? (watched ? "run" : "report"));
  const plan = useReport(rehearsal).data?.safer;
  const comparable = !!plan?.sql && !saferOf;
  const show = (next: string) => setParams({ view: next }, { replace: true });

  const queryClient = useQueryClient();
  const live = useLiveEvents(id, view === "run", () => {
    if (!active) return;
    void queryClient.invalidateQueries({ queryKey: ["rehearsal", id] });
    void queryClient.invalidateQueries({ queryKey: ["rehearsals"] });
  });
  const stage = active ? stageBadge(live.events) : undefined;

  return (
    <Frame
      rehearsal={rehearsal}
      badge={
        stage ? (
          <Badge variant="soft" dot="pulse">
            {live.over ? "Finishing" : stage}
          </Badge>
        ) : (
          <StatusBadge status={status} verdict={verdict} />
        )
      }
      action={
        active ? (
          <ForMembers>
            <CancelButton id={id} />
          </ForMembers>
        ) : saferOf ? (
          <Link to={`${pathOf(saferOf)}?view=compare`} className={buttonVariants()}>
            Compare with the original
          </Link>
        ) : (
          <ForMembers>
            <Link
              to={`/rehearsals/new?from=${id}`}
              className={buttonVariants({ variant: "outline" })}
            >
              <RepeatIcon size={16} />
              Run again
            </Link>
          </ForMembers>
        )
      }
    >
      {active ? null : (
        <div className={`flex flex-col items-start gap-6 ${appear}`}>
          <SegmentedControl
            aria-label="What to show"
            options={comparable ? [report, run, compare] : [report, run]}
            defaultValue="report"
            value={view}
            onValueChange={show}
          />
          {view === "run" ? (
            <Ending rehearsal={rehearsal} onOpenReport={() => show("report")} />
          ) : null}
        </div>
      )}
      {view === "run" ? (
        active || live.over ? (
          <RunView rehearsal={rehearsal} {...live} over={!active} />
        ) : (
          <div role="status" className="flex items-center gap-3 text-muted">
            <Spinner size="sm" /> Loading the recording…
          </div>
        )
      ) : (
        <div key={view} className={appear}>
          {view === "compare" && comparable ? (
            <CompareView original={rehearsal} plan={plan} />
          ) : (
            <ReportView rehearsal={rehearsal} onCompare={() => show("compare")} />
          )}
        </div>
      )}
    </Frame>
  );
}

const appear =
  "transition-[opacity,translate] duration-500 ease-out starting:translate-y-2 starting:opacity-0";

const endings = {
  dangerous: { tone: "danger", title: "This migration is dangerous" },
  risky: { tone: "warning", title: "This migration is risky" },
  safe: { tone: "success", title: "This migration is safe" },
} as const;

/** Tells somebody who looks at the run how it ended. */
function Ending({ rehearsal, onOpenReport }: { rehearsal: Rehearsal; onOpenReport: () => void }) {
  if (!rehearsal.verdict) return <NoReport rehearsal={rehearsal} />;
  return (
    <Alert
      {...endings[rehearsal.verdict]}
      className="w-full"
      action={
        <Button size="sm" variant="outline" onClick={onOpenReport}>
          See the report
        </Button>
      }
    >
      {rehearsal.longestWaitMs > 0
        ? `The longest wait was ${duration(rehearsal.longestWaitMs)}.`
        : "It was too quick to meet any request."}
      {rehearsal.saferId ? " We also wrote a safer version, and rehearse it next." : null}
    </Alert>
  );
}

const rowsText = ({ rows = 0, tableSizes }: Rehearsal["settings"]) =>
  hasSizes(tableSizes)
    ? `real table sizes up to ${count(rows)} rows`
    : `${count(rows)} rows in each table`;

type FrameProps = {
  rehearsal: Rehearsal;
  badge: ReactNode;
  action: ReactNode;
  children: ReactNode;
};

function Frame({ rehearsal, badge, action, children }: FrameProps) {
  const { name, createdAt, settings, saferOf } = rehearsal;
  const pathOf = useRehearsalPath();
  const list = useIsSample()
    ? { label: "Sample", href: "/sample" }
    : { label: "Rehearsals", href: "/" };
  return (
    <Page
      title={saferOf ? "Safer version" : name}
      parents={saferOf ? [list, { label: name, href: pathOf(saferOf) }] : [list]}
      description={
        <span className="flex flex-wrap items-center gap-2">
          {badge}
          {rehearsal.projectId ? (
            <Link
              to={`/projects/${rehearsal.projectId}`}
              className="font-medium text-foreground underline-offset-4 hover:underline"
            >
              {rehearsal.project}
            </Link>
          ) : null}
          {rehearsal.pullRequest ? (
            <a
              href={rehearsal.pullRequest.url}
              target="_blank"
              rel="noreferrer"
              title={rehearsal.pullRequest.title}
              className="inline-flex items-center gap-1.5 font-medium text-foreground underline-offset-4 hover:underline"
            >
              <GitPullRequestIcon size={15} />
              Pull request #{rehearsal.pullRequest.number}
            </a>
          ) : null}
          <span title={exactTime(createdAt)}>
            {`PostgreSQL ${settings.postgresVersion}, ${rowsText(settings)}, ${ago(createdAt)}`}
          </span>
        </span>
      }
      actions={action}
    >
      {children}
    </Page>
  );
}
