import type { ProjectSummary } from "@rehearsal/api-client";
import { Alert, Bone, buttonVariants, DatabaseIcon, EmptyState, PlusIcon } from "@rehearsal/ui";
import { useQuery } from "@tanstack/react-query";
import { Link } from "react-router";
import { api } from "@/lib/api";
import { ago, count } from "@/lib/format";
import { Page } from "@/lib/page";
import { StatusBadge } from "@/lib/status-badge";
import { ForMembers } from "@/lib/use-me";

const newButton = (
  <ForMembers>
    <Link to="/projects/new" className={buttonVariants()}>
      <PlusIcon size={16} />
      New project
    </Link>
  </ForMembers>
);

export function ProjectsPage() {
  const { data, error } = useQuery({
    queryKey: ["projects"],
    queryFn: ({ signal }) => api.listProjects(signal),
    refetchInterval: 15_000,
  });
  const empty = data?.length === 0;
  return (
    <Page
      title="Projects"
      description="One project for each production database."
      actions={empty ? null : newButton}
    >
      {error ? (
        <Alert tone="danger" title="The projects could not be loaded">
          {error.message}
        </Alert>
      ) : null}
      {empty ? (
        <section className="flex min-h-[420px] items-center justify-center rounded-2xl border border-border bg-surface">
          <EmptyState
            icon={<DatabaseIcon size={32} />}
            title="No projects yet"
            description="A project remembers your schema and your test conditions, so a new rehearsal only needs the migration."
            actions={newButton}
          />
        </section>
      ) : (
        <div className="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3">
          {data
            ? data.map((project) => <ProjectCard key={project.id} project={project} />)
            : error
              ? null
              : [0, 1, 2].map((i) => <Bone key={i} className="h-[178px] rounded-2xl" />)}
        </div>
      )}
    </Page>
  );
}

function ProjectCard({ project }: { project: ProjectSummary }) {
  const { id, name, settings, schema, rehearsals, last } = project;
  return (
    <section className="relative flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 transition-colors hover:border-accent">
      <div className="flex items-start gap-3">
        <span className="flex size-10 shrink-0 items-center justify-center rounded-lg bg-surface-overlay text-muted">
          <DatabaseIcon size={18} />
        </span>
        <div className="min-w-0">
          <h2 className="font-display text-[17px] leading-6 font-semibold [overflow-wrap:anywhere]">
            {/* The link covers the whole card. */}
            <Link to={`/projects/${id}`} className="after:absolute after:inset-0">
              {name}
            </Link>
          </h2>
          <p className="text-xs text-subtle">
            PostgreSQL {settings.postgresVersion}, {count(schema.tables)}{" "}
            {schema.tables === 1 ? "table" : "tables"}
          </p>
        </div>
      </div>
      <div className="mt-auto flex items-center justify-between gap-3 border-t border-border pt-4">
        {last ? (
          <>
            <div className="min-w-0">
              <div className="truncate font-mono text-[13px]">{last.name}</div>
              <div className="text-xs text-subtle">
                {ago(last.createdAt)}, {count(rehearsals)}{" "}
                {rehearsals === 1 ? "rehearsal" : "rehearsals"}
              </div>
            </div>
            <StatusBadge status={last.status} verdict={last.verdict} />
          </>
        ) : (
          <span className="text-muted">No rehearsals yet</span>
        )}
      </div>
    </section>
  );
}
