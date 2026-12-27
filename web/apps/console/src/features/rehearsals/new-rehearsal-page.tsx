import { useState } from "react";
import type { ProjectSummary, Rehearsal } from "@rehearsal/api-client";
import {
  Accordion,
  AccordionItem,
  Alert,
  Button,
  buttonVariants,
  CodeEditor,
  DatabaseIcon,
  Field,
  Input,
  PlayIcon,
  Select,
  Spinner,
} from "@rehearsal/ui";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useSearchParams } from "react-router";
import { api } from "@/lib/api";
import { Card } from "@/lib/card";
import { ConditionFields, LimitFields, toConditions } from "@/lib/conditions";
import { ago, count, duration } from "@/lib/format";
import { Page } from "@/lib/page";
import { type Schema, SchemaCard } from "@/lib/schema-card";
import { SqlDropzone } from "@/lib/sql-dropzone";
import { Hints } from "./hints";

/**
 * With ?from=<id> in the address, the form starts with that rehearsal. With
 * ?project=<id>, it starts with that project.
 */
export function NewRehearsalPage() {
  const [params] = useSearchParams();
  const from = params.get("from");
  const projects = useQuery({
    queryKey: ["projects"],
    queryFn: ({ signal }) => api.listProjects(signal),
  });
  const source = useQuery({
    queryKey: ["rehearsal", from],
    queryFn: ({ signal }) => api.rehearsal(from!, signal),
    enabled: from !== null,
  });

  return (
    <Page
      title="New rehearsal"
      description="Paste a migration. It runs on a throwaway database, never on yours."
      parents={[{ label: "Rehearsals", href: "/" }]}
    >
      {source.isLoading || projects.isLoading ? (
        <div className="flex items-center gap-3 text-muted" role="status">
          <Spinner size="sm" /> Loading…
        </div>
      ) : (
        <>
          {source.error ? (
            <Alert tone="warning" title="The earlier rehearsal could not be loaded">
              {source.error.message} You can still start a new one.
            </Alert>
          ) : null}
          {projects.error ? (
            <Alert tone="warning" title="Your projects could not be loaded">
              {projects.error.message} You can still add a schema below.
            </Alert>
          ) : null}
          <Form
            key={source.data?.id}
            source={source.data}
            projects={projects.data ?? []}
            wanted={params.get("project")}
          />
        </>
      )}
    </Page>
  );
}

type FormProps = {
  source?: Rehearsal;
  projects: ProjectSummary[];
  /** The ID of the project in the address. */
  wanted: string | null;
};

const noProject = "none";

function Form({ source, projects, wanted }: FormProps) {
  // Without a wish, start with the project that was used last.
  const [projectId, setProjectId] = useState(
    () => projects.find((p) => p.id === (source ? source.projectId : (wanted ?? p.id)))?.id,
  );
  const project = projects.find((p) => p.id === projectId);
  const [name, setName] = useState(source?.name ?? "");
  const [migration, setMigration] = useState(source?.migrationSql ?? "");
  // A repeated rehearsal keeps its own schema, even if the project has a newer one.
  const [schema, setSchema] = useState<Schema | null>(
    source ? { sql: source.schemaSql, from: source.name } : null,
  );
  const [conditions, setConditions] = useState(() =>
    toConditions(source?.settings ?? project?.settings),
  );
  const { oneTransaction } = conditions;

  const choose = (id: string) => {
    const next = projects.find((p) => p.id === id);
    setProjectId(next?.id);
    if (next) {
      setSchema(null);
      setConditions(toConditions(next.settings));
    }
  };

  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const create = useMutation({
    mutationFn: () =>
      api.createRehearsal({
        name,
        migrationSql: migration,
        projectId,
        schemaSql: schema?.sql,
        settings: conditions,
      }),
    onSuccess: (created) => {
      void queryClient.invalidateQueries({ queryKey: ["rehearsals"] });
      void queryClient.invalidateQueries({ queryKey: ["projects"] });
      void navigate(`/rehearsals/${created.id}`);
    },
  });

  return (
    <form
      className="grid items-start gap-6 xl:grid-cols-[minmax(0,1fr)_380px]"
      onSubmit={(event) => {
        event.preventDefault();
        create.mutate();
      }}
      // The old complaint may no longer be true.
      onInput={() => {
        if (create.isError) create.reset();
      }}
    >
      <div className="flex min-w-0 flex-col gap-4">
        <CodeEditor
          value={migration}
          onValueChange={setMigration}
          language="sql"
          filename={name.trim() ? `${name.trim()}.sql` : "migration.sql"}
          height={320}
        />
        <Hints migration={migration} oneTransaction={oneTransaction} />
        <SqlDropzone
          title="Or drop a .sql file here"
          hint="One migration file, up to 1 MB"
          maxSize={1 << 20}
          onRead={(sql, file) => {
            setMigration(sql);
            setName((current) => current || file.replace(/\.sql$/i, ""));
          }}
        />
        {project && !schema ? (
          <ProjectSchemaCard project={project} />
        ) : (
          <SchemaCard schema={schema} onChange={setSchema} />
        )}
      </div>

      <div className="flex flex-col gap-4 xl:sticky xl:top-8">
        <Card title="Test conditions">
          {projects.length > 0 ? (
            <Field label="Project" hint="It gives the schema and the test conditions.">
              <Select
                aria-label="Project"
                options={[
                  ...projects.map((p) => ({ value: p.id, label: p.name })),
                  { value: noProject, label: "No project" },
                ]}
                value={projectId ?? noProject}
                onValueChange={choose}
              />
            </Field>
          ) : null}
          <Field label="Name" htmlFor="name">
            <Input
              id="name"
              value={name}
              maxLength={100}
              placeholder="add_orders_status_index"
              onChange={(event) => setName(event.target.value)}
            />
          </Field>
          <ConditionFields value={conditions} onChange={setConditions} />
          <Accordion type="single" collapsible>
            <AccordionItem
              value="limits"
              title={
                <span className="flex flex-col items-start">
                  Verdict limits
                  <span className="text-xs font-normal text-subtle">
                    Risky from {duration(conditions.riskyMs)}, Dangerous from{" "}
                    {duration(conditions.dangerousMs)}
                  </span>
                </span>
              }
            >
              <LimitFields value={conditions} onChange={setConditions} />
            </AccordionItem>
          </Accordion>
          <Button type="submit" className="w-full" disabled={create.isPending}>
            <PlayIcon size={16} />
            {create.isPending ? "Starting…" : "Start rehearsal"}
          </Button>
        </Card>
        {create.error ? (
          <Alert tone="danger" title="The rehearsal did not start">
            <span className="whitespace-pre-line">{create.error.message}</span>
          </Alert>
        ) : null}
      </div>
    </form>
  );
}

function ProjectSchemaCard({ project: { id, name, schema } }: { project: ProjectSummary }) {
  return (
    <Card
      title="Schema before the migration"
      aside={
        <Link to={`/projects/${id}`} className={buttonVariants({ variant: "outline", size: "sm" })}>
          Open the project
        </Link>
      }
    >
      <div className="flex flex-wrap items-center gap-3">
        <span className="flex size-10 items-center justify-center rounded-lg bg-surface-overlay text-muted">
          <DatabaseIcon size={18} />
        </span>
        <div>
          <div className="font-medium">
            {name}, version {schema.number}
          </div>
          <div className="text-xs text-subtle">
            {count(schema.tables)} {schema.tables === 1 ? "table" : "tables"}, uploaded{" "}
            {ago(schema.createdAt)}
          </div>
        </div>
      </div>
    </Card>
  );
}
