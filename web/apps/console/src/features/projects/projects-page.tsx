import { DatabaseIcon, EmptyState } from "@rehearsal/ui";
import { Page } from "@/lib/page";

export function ProjectsPage() {
  return (
    <Page title="Projects" description="One project for each production database.">
      <section className="flex min-h-[420px] items-center justify-center rounded-2xl border border-border bg-surface">
        <EmptyState
          icon={<DatabaseIcon />}
          title="No projects yet"
          description="A project holds the schema and test conditions that your migrations run against."
        />
      </section>
    </Page>
  );
}
