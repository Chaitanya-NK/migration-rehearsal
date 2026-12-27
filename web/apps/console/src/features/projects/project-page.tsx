import { useState } from "react";
import { ApiError, type Project } from "@rehearsal/api-client";
import {
  Alert,
  Badge,
  Button,
  buttonVariants,
  EmptyState,
  Field,
  formatBytes,
  Input,
  PlusIcon,
  Spinner,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@rehearsal/ui";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useParams } from "react-router";
import { api } from "@/lib/api";
import { Card } from "@/lib/card";
import { ConditionFields, LimitFields, toConditions } from "@/lib/conditions";
import { ago, count, duration, exactTime } from "@/lib/format";
import { Page } from "@/lib/page";
import { SqlDropzone } from "@/lib/sql-dropzone";
import { StatusBadge } from "@/lib/status-badge";
import { ForMembers, ForOwners, useMe } from "@/lib/use-me";
import { DeleteProject } from "./delete-project";
import { PullRequests } from "./pull-requests";

const parents = [{ label: "Projects", href: "/projects" }];

export function ProjectPage() {
  const id = useParams().id!;
  const { data, error } = useQuery({
    queryKey: ["project", id],
    queryFn: ({ signal }) => api.project(id, signal),
    // The worker looks at GitHub all the time, and may find a problem.
    refetchInterval: ({ state }) => (state.data?.repository ? 15_000 : false),
  });
  if (error && !data) {
    const unknown = error instanceof ApiError && (error.status === 404 || error.status === 400);
    return (
      <Page title={unknown ? "No such project" : "Project"} description="" parents={parents}>
        <Alert
          tone="danger"
          title={unknown ? "There is no such project" : "It could not be loaded"}
        >
          {unknown ? "It may have been deleted." : error.message}
        </Alert>
      </Page>
    );
  }
  if (!data) return <Spinner size="sm" label="Loading the project" />;
  return <Loaded key={id} project={data} />;
}

function Loaded({ project }: { project: Project }) {
  const { id, name, settings, schemas } = project;
  return (
    <Page
      title={name}
      description={`PostgreSQL ${settings.postgresVersion}, ${count(schemas[0]?.tables ?? 0)} tables`}
      parents={parents}
      actions={
        <ForMembers>
          <Link to={`/rehearsals/new?project=${id}`} className={buttonVariants()}>
            <PlusIcon size={16} />
            New rehearsal
          </Link>
        </ForMembers>
      }
    >
      <div className="grid items-start gap-6 xl:grid-cols-[minmax(0,1fr)_380px]">
        <div className="flex min-w-0 flex-col gap-6">
          <Latest id={id} />
          <PullRequests project={project} />
          <Schemas project={project} />
          <ForOwners>
            <DeleteProject project={project} />
          </ForOwners>
        </div>
        <SettingsForm project={project} />
      </div>
    </Page>
  );
}

/** The rehearsals of this project, newest first. */
function Latest({ id }: { id: string }) {
  const { data, error } = useQuery({
    // It starts like the list of all rehearsals, so everything that refreshes that one
    // refreshes this one too.
    queryKey: ["rehearsals", { project: id }],
    queryFn: ({ signal }) => api.listRehearsals({ project: id, limit: 5 }, signal),
    refetchInterval: 5_000,
  });
  return (
    <Card title="Latest rehearsals">
      {error ? (
        <Alert tone="danger" title="They could not be loaded">
          {error.message}
        </Alert>
      ) : null}
      {data?.items.length === 0 ? (
        <EmptyState title="No rehearsals yet" description="Start one with the button above." />
      ) : (
        <ul className="-my-1 flex flex-col divide-y divide-border">
          {data?.items.map((r) => (
            <li key={r.id} className="relative flex items-center gap-3 py-3">
              <div className="min-w-0 flex-1">
                <Link
                  to={`/rehearsals/${r.id}`}
                  className="font-mono text-[13px] font-medium [overflow-wrap:anywhere] after:absolute after:inset-0"
                >
                  {r.name}
                </Link>
                <div className="text-xs text-subtle">
                  {r.pullRequest ? `Pull request #${r.pullRequest.number}, ` : ""}
                  {ago(r.createdAt)}
                  {r.longestWaitMs > 0 ? `, slowest request ${duration(r.longestWaitMs)}` : ""}
                </div>
              </div>
              <StatusBadge status={r.status} verdict={r.verdict} />
            </li>
          ))}
        </ul>
      )}
    </Card>
  );
}

function Schemas({ project: { id, schemas } }: { project: Project }) {
  const [adding, setAdding] = useState(false);
  const queryClient = useQueryClient();
  const upload = useMutation({
    mutationFn: (sql: string) => api.uploadSchema(id, sql),
    onSuccess: (changed) => {
      setAdding(false);
      queryClient.setQueryData(["project", id], changed);
      void queryClient.invalidateQueries({ queryKey: ["projects"] });
    },
  });
  const unchanged = upload.data && upload.variables !== undefined && !adding && upload.isSuccess;
  return (
    <Card
      title="Schemas"
      description="New rehearsals use the newest one. We keep the last 10."
      aside={
        <ForMembers>
          <Button
            variant="outline"
            size="sm"
            disabled={upload.isPending}
            onClick={() => {
              upload.reset();
              setAdding(!adding);
            }}
          >
            {adding ? "Cancel" : "Upload a new one"}
          </Button>
        </ForMembers>
      }
    >
      {adding ? (
        upload.isPending ? (
          <Spinner size="sm" label="Checking the schema" />
        ) : (
          <SqlDropzone
            title="Drop the new schema.sql here"
            hint="Made with pg_dump --schema-only, up to 20 MB"
            maxSize={20 << 20}
            onRead={(sql) => upload.mutate(sql)}
          />
        )
      ) : null}
      {upload.error ? (
        <Alert tone="danger" title="This schema was not saved">
          {upload.error.message}
        </Alert>
      ) : null}
      {unchanged ? (
        <Alert tone="success" title={`Version ${schemas[0]?.number} is in use`} />
      ) : null}
      <Table withBorder={false} wrapperClassName="-mx-5 w-auto border-t border-border">
        <TableHead>
          <TableRow className="bg-surface-raised">
            <TableHeader className="pl-5">Version</TableHeader>
            <TableHeader className="text-right">Tables</TableHeader>
            <TableHeader className="hidden text-right sm:table-cell">Size</TableHeader>
            <TableHeader>Uploaded</TableHeader>
            <TableHeader className="hidden sm:table-cell">By</TableHeader>
          </TableRow>
        </TableHead>
        <TableBody>
          {schemas.map((schema, i) => (
            <TableRow key={schema.number}>
              <TableCell className="pl-5 whitespace-nowrap">
                <span className="mr-2 font-mono text-[13px]">{schema.number}</span>
                {i === 0 ? <Badge variant="soft">In use</Badge> : null}
              </TableCell>
              <TableCell className="text-right font-mono text-[13px]">
                {count(schema.tables)}
              </TableCell>
              <TableCell className="hidden text-right font-mono text-[13px] whitespace-nowrap sm:table-cell">
                {formatBytes(schema.size)}
              </TableCell>
              <TableCell className="whitespace-nowrap text-muted">
                <time dateTime={schema.createdAt} title={exactTime(schema.createdAt)}>
                  {ago(schema.createdAt)}
                </time>
              </TableCell>
              <TableCell className="hidden text-muted sm:table-cell">
                {schema.uploadedBy ?? "–"}
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </Card>
  );
}

function SettingsForm({ project }: { project: Project }) {
  const [name, setName] = useState(project.name);
  const [conditions, setConditions] = useState(() => toConditions(project.settings));
  const queryClient = useQueryClient();
  const save = useMutation({
    mutationFn: () => api.updateProject(project.id, { name, settings: conditions }),
    onSuccess: (changed) => {
      queryClient.setQueryData(["project", project.id], changed);
      setName(changed.name);
      void queryClient.invalidateQueries({ queryKey: ["projects"] });
    },
  });
  const saved = toConditions(project.settings);
  const changed =
    name !== project.name ||
    (Object.keys(saved) as (keyof typeof saved)[]).some((key) => saved[key] !== conditions[key]);
  const viewer = useMe().data?.role === "viewer";
  return (
    <form
      inert={viewer}
      className="flex flex-col gap-4 xl:sticky xl:top-8"
      onSubmit={(event) => {
        event.preventDefault();
        save.mutate();
      }}
    >
      <Card
        title="Settings"
        description={
          viewer
            ? "Only members and owners can change these."
            : "Every new rehearsal of this project starts with these."
        }
      >
        <Field label="Project name" htmlFor="project-name">
          <Input
            id="project-name"
            value={name}
            maxLength={60}
            onChange={(event) => setName(event.target.value)}
          />
        </Field>
        <ConditionFields value={conditions} onChange={setConditions} />
        <div className="flex flex-col gap-1 border-t border-border pt-4">
          <h3 className="font-medium">Verdict limits</h3>
          <LimitFields value={conditions} onChange={setConditions} />
        </div>
        <ForMembers>
          <Button type="submit" className="w-full" disabled={!changed || save.isPending}>
            {save.isPending ? "Saving…" : changed ? "Save changes" : "Saved"}
          </Button>
        </ForMembers>
      </Card>
      {save.error ? (
        <Alert tone="danger" title="The changes were not saved">
          <span className="whitespace-pre-line">{save.error.message}</span>
        </Alert>
      ) : null}
    </form>
  );
}
