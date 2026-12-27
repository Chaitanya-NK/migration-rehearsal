import { useState } from "react";
import type { Connection, Project, RepositoryChoice } from "@rehearsal/api-client";
import {
  Alert,
  Badge,
  Button,
  buttonVariants,
  ExternalLinkIcon,
  Field,
  GitPullRequestIcon,
  Input,
  Select,
  Spinner,
  Switch,
} from "@rehearsal/ui";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "@/lib/api";
import { Card } from "@/lib/card";
import { ago } from "@/lib/format";
import { ForMembers, useMe } from "@/lib/use-me";

/** Connects a repository, so that its pull requests get a check. */
export function PullRequests({ project: { id, repository } }: { project: Project }) {
  const [editing, setEditing] = useState(false);
  const viewer = useMe().data?.role === "viewer";
  return (
    <Card
      title="Pull requests"
      description="New migrations in a pull request are rehearsed, and GitHub shows the verdict."
      aside={
        repository ? (
          <ForMembers>
            <Button variant="outline" size="sm" onClick={() => setEditing(!editing)}>
              {editing ? "Cancel" : "Change"}
            </Button>
          </ForMembers>
        ) : null
      }
    >
      {repository && !editing ? (
        <Connected repository={repository} />
      ) : viewer ? (
        <p className="text-muted">No repository is connected.</p>
      ) : (
        <Choose id={id} current={repository} onDone={() => setEditing(false)} />
      )}
    </Card>
  );
}

function Connected({ repository }: { repository: Connection }) {
  const { name, folder, failDangerous, lookedAt, problem } = repository;
  return (
    <>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <a
          href={`https://github.com/${name}/pulls`}
          target="_blank"
          rel="noreferrer"
          className="inline-flex min-w-0 items-center gap-2 font-medium underline-offset-4 hover:underline"
        >
          <GitPullRequestIcon size={16} className="shrink-0" />
          <span className="[overflow-wrap:anywhere]">{name}</span>
        </a>
        {problem ? (
          <Badge variant="warning">Needs attention</Badge>
        ) : (
          <Badge variant="success" dot>
            Connected
          </Badge>
        )}
      </div>
      <p className="text-muted">
        We watch for new .sql files in{" "}
        {folder ? <code className="font-mono text-[13px]">{folder}</code> : "the whole repository"}.
        A dangerous migration {failDangerous ? "makes the check fail" : "does not fail the check"}.{" "}
        {lookedAt ? `Last look: ${ago(lookedAt)}.` : "The first look follows in a few seconds."}
      </p>
      {problem ? <Alert tone="warning" title={problem} /> : null}
    </>
  );
}

type ChooseProps = { id: string; current?: Connection | undefined; onDone: () => void };

function Choose({ id, current, onDone }: ChooseProps) {
  const { data, error, refetch, isFetching } = useQuery({
    queryKey: ["repositories"],
    queryFn: ({ signal }) => api.repositories(signal),
    // Somebody may come back from GitHub, where they have just installed the app.
    refetchOnWindowFocus: "always",
  });
  if (data) {
    if (!data.available) return <NotSetUp />;
    if (data.repositories.length === 0) return <Install url={data.installUrl} />;
    return <Form id={id} current={current} choice={data} onDone={onDone} />;
  }
  if (!error) return <Spinner size="sm" label="Asking GitHub" />;
  return (
    <Alert
      tone="danger"
      title="The repositories could not be loaded"
      action={
        <Button size="sm" variant="outline" disabled={isFetching} onClick={() => void refetch()}>
          Try again
        </Button>
      }
    >
      {error.message}
    </Alert>
  );
}

const NotSetUp = () => (
  <Alert tone="info" title="This server is not connected to GitHub yet">
    Set GITHUB_PRIVATE_KEY and restart. The file docs/github-pull-requests.md has every step.
  </Alert>
);

function Install({ url }: { url?: string | undefined }) {
  return (
    <div className="flex flex-col items-start gap-3">
      <p className="text-muted">
        Choose which repositories the app may see. Come back here afterwards.
      </p>
      <a href={url} target="_blank" rel="noreferrer" className={buttonVariants()}>
        Choose repositories at GitHub
        <ExternalLinkIcon size={16} />
      </a>
    </div>
  );
}

function Form({ id, current, choice, onDone }: ChooseProps & { choice: RepositoryChoice }) {
  const [repository, setRepository] = useState(current ? String(current.id) : "");
  const [folder, setFolder] = useState(current?.folder ?? "db/migrations");
  const [failDangerous, setFailDangerous] = useState(current?.failDangerous ?? true);
  const queryClient = useQueryClient();
  const done = (changed: Project) => {
    queryClient.setQueryData(["project", id], changed);
    onDone();
  };
  const connect = useMutation({
    mutationFn: () =>
      api.connectRepository(id, { repositoryId: Number(repository), folder, failDangerous }),
    onSuccess: done,
  });
  const disconnect = useMutation({
    mutationFn: () => api.disconnectRepository(id),
    onSuccess: done,
  });
  const busy = connect.isPending || disconnect.isPending;
  const problem = connect.error ?? disconnect.error;
  return (
    <form
      className="flex flex-col gap-5"
      onSubmit={(event) => {
        event.preventDefault();
        connect.mutate();
      }}
    >
      <div className="grid gap-5 sm:grid-cols-2">
        <Field label="Repository">
          <Select
            aria-label="Repository"
            placeholder="Choose one"
            options={choice.repositories.map((r) => ({ value: String(r.id), label: r.name }))}
            value={repository}
            onValueChange={setRepository}
          />
        </Field>
        <Field label="Migrations folder" htmlFor="folder" hint="Leave it empty for all folders.">
          <Input
            id="folder"
            value={folder}
            spellCheck={false}
            className="font-mono text-[13px]"
            onChange={(event) => setFolder(event.target.value)}
          />
        </Field>
      </div>
      <Switch
        label="Fail the check when Dangerous"
        description="It blocks merging if your branch rules require the check."
        checked={failDangerous}
        onCheckedChange={setFailDangerous}
      />
      {problem ? (
        <Alert tone="danger" title="It was not saved">
          {problem.message}
        </Alert>
      ) : null}
      <div className="flex flex-wrap items-center gap-3">
        <Button type="submit" disabled={!repository || busy}>
          {connect.isPending ? "Saving…" : current ? "Save changes" : "Connect"}
        </Button>
        {current ? (
          <Button
            type="button"
            variant="outline"
            disabled={busy}
            onClick={() => disconnect.mutate()}
          >
            {disconnect.isPending ? "Disconnecting…" : "Disconnect"}
          </Button>
        ) : null}
        <a
          href={choice.installUrl}
          target="_blank"
          rel="noreferrer"
          className="text-sm text-muted underline underline-offset-4 hover:text-foreground"
        >
          Is yours missing?
        </a>
      </div>
    </form>
  );
}
