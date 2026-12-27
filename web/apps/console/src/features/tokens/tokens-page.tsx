import type { ApiToken } from "@rehearsal/api-client";
import {
  Alert,
  Badge,
  CodeBlock,
  EmptyState,
  KeyIcon,
  Spinner,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@rehearsal/ui";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "@/lib/api";
import { Ask } from "@/lib/ask";
import { ago, exactTime, isPast } from "@/lib/format";
import { Page } from "@/lib/page";
import { ForMembers } from "@/lib/use-me";
import { CreateToken } from "./create-token";

const example = `export REHEARSAL_TOKEN=rhl_...
rehearse check --project storefront db/migrations/0042_add_index.sql`;

/** The access of programs, such as a CI job. */
export function TokensPage() {
  const { data, error } = useQuery({
    queryKey: ["tokens"],
    queryFn: ({ signal }) => api.tokens(signal),
  });
  return (
    <Page
      title="API tokens"
      description="For the command line and your own CI."
      // It stays in one place, because its dialog holds a secret that nobody can see again.
      actions={
        <ForMembers>
          <CreateToken />
        </ForMembers>
      }
    >
      {error ? (
        <Alert tone="danger" title="The tokens could not be loaded">
          {error.message}
        </Alert>
      ) : null}
      <CodeBlock files={{ name: "Terminal", language: "bash", code: example }} />
      {data ? (
        <section className="overflow-hidden rounded-2xl border border-border bg-surface">
          {data.length > 0 ? (
            <Rows tokens={data} />
          ) : (
            <div className="py-12">
              <EmptyState
                icon={<KeyIcon size={32} />}
                title="No tokens yet"
                description="With a token, your CI can rehearse a migration and stop if it is dangerous."
              />
            </div>
          )}
        </section>
      ) : error ? null : (
        <Spinner size="sm" label="Loading the tokens" />
      )}
    </Page>
  );
}

function Rows({ tokens }: { tokens: ApiToken[] }) {
  const queryClient = useQueryClient();
  const wide = "hidden md:table-cell";
  return (
    <Table withBorder={false}>
      <TableHead>
        <TableRow className="bg-surface-raised">
          <TableHeader className="pl-5">Name</TableHeader>
          <TableHeader className={wide}>Can do</TableHeader>
          <TableHeader className={wide}>Last used</TableHeader>
          <TableHeader>Expires</TableHeader>
          <TableHeader className="pr-5">
            <span className="sr-only">Actions</span>
          </TableHeader>
        </TableRow>
      </TableHead>
      <TableBody>
        {tokens.map(({ id, name, hint, canRun, user, usedAt, expiresAt }) => (
          <TableRow key={id}>
            <TableCell className="pl-5">
              <div className="font-medium [overflow-wrap:anywhere]">{name}</div>
              <div className="text-xs text-subtle">
                <span className="font-mono">rhl_…{hint}</span>, {user}
              </div>
            </TableCell>
            <TableCell className={wide}>{canRun ? "Start rehearsals" : "Only read"}</TableCell>
            <TableCell className={`${wide} text-muted`}>
              {usedAt ? <time title={exactTime(usedAt)}>{ago(usedAt)}</time> : "Never"}
            </TableCell>
            <TableCell className="text-muted">
              {isPast(expiresAt) ? (
                <Badge variant="warning">Expired</Badge>
              ) : (
                <time dateTime={expiresAt} title={exactTime(expiresAt)}>
                  {date.format(new Date(expiresAt))}
                </time>
              )}
            </TableCell>
            <TableCell className="pr-5 text-right">
              <Ask
                action="Revoke"
                label={`Revoke ${name}`}
                title={`Revoke ${name}?`}
                run={() => api.revokeToken(id)}
                done={() => queryClient.invalidateQueries({ queryKey: ["tokens"] })}
              >
                Every program that uses it loses access at once.
              </Ask>
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

const date = new Intl.DateTimeFormat("en", { dateStyle: "medium" });
