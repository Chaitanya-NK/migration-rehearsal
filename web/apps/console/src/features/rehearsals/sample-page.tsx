import { useState } from "react";
import type { Rehearsal, RehearsalEvent, Report } from "@rehearsal/api-client";
import { Alert, buttonVariants, GitBranchIcon } from "@rehearsal/ui";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { Link, useParams } from "react-router";
import { RecordingContext } from "./recording";
import { RehearsalPage } from "./rehearsal-page";
import { Brand } from "@/lib/brand";
import file from "./sample-recording.json";

const repository = "https://github.com/Chaitanya-NK/migration-rehearsal";

// The answers of the server for one real rehearsal and its safer version. To record it
// again, save what GET /api/v1/rehearsals/{id}, /report and /events return.
const { original, safer, originalReport, saferReport, originalEvents, saferEvents } =
  file as unknown as {
    original: Rehearsal;
    safer: Rehearsal;
    originalReport: Report;
    saferReport: Report;
    originalEvents: RehearsalEvent[];
    saferEvents: RehearsalEvent[];
  };

const recording = {
  events: { [original.id]: originalEvents, [safer.id]: saferEvents },
  path: (id: string) => (id === safer.id ? "/sample/safer" : "/sample"),
};

/** A memory that knows every answer already, so nothing here asks the server. */
function createSampleClient() {
  const client = new QueryClient({
    defaultOptions: { queries: { staleTime: Infinity, gcTime: Infinity, retry: false } },
  });
  client.setQueryData(["me"], { role: "viewer" });
  for (const [rehearsal, report] of [
    [original, originalReport],
    [safer, saferReport],
  ] as const) {
    client.setQueryData(["rehearsal", rehearsal.id], rehearsal);
    client.setQueryData(["report", rehearsal.id], report);
  }
  return client;
}

/** A real report that everybody can look at, without an account. */
export function SamplePage() {
  const [client] = useState(createSampleClient);
  const shown = useParams().version === "safer" ? safer : original;
  return (
    <div className="min-h-dvh bg-background text-sm text-foreground">
      <header className="sticky top-0 z-20 border-b border-border bg-surface">
        <div className="mx-auto flex max-w-6xl flex-wrap items-center justify-between gap-3 px-4 py-3 md:px-8">
          <Brand />
          <div className="flex items-center gap-2">
            <a
              href={repository}
              target="_blank"
              rel="noreferrer"
              className={buttonVariants({ variant: "outline", size: "sm" })}
            >
              <GitBranchIcon size={15} />
              See the code
            </a>
            <Link to="/" className={buttonVariants({ size: "sm" })}>
              Sign in
            </Link>
          </div>
        </div>
      </header>
      <main className="mx-auto flex max-w-6xl flex-col gap-6 px-4 py-6 md:px-8 md:py-8">
        {shown === original ? (
          <Alert tone="info" title="This is a sample, from a real rehearsal">
            Somebody adds a column to a table of an invented shop. On its own, that takes a few
            milliseconds. But a colleague has just started a slow report on the same table. Choose
            Compare to see how to avoid the damage.
          </Alert>
        ) : null}
        <RecordingContext value={recording}>
          <QueryClientProvider client={client}>
            <RehearsalPage key={shown.id} id={shown.id} />
          </QueryClientProvider>
        </RecordingContext>
      </main>
    </div>
  );
}
