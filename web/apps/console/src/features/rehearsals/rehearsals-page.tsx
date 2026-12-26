import { EmptyState, PlayCircleIcon } from "@rehearsal/ui";
import { Page } from "@/lib/page";

export function RehearsalsPage() {
  return (
    <Page title="Rehearsals" description="Every migration your team has tested before production.">
      <section className="flex min-h-[420px] items-center justify-center rounded-2xl border border-border bg-surface">
        <EmptyState
          icon={<PlayCircleIcon />}
          title="No rehearsals yet"
          description="Rehearsals arrive in milestone 2, once the engine and its job queue are ready."
        />
      </section>
    </Page>
  );
}
