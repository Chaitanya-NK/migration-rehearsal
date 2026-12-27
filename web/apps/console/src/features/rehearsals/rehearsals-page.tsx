import { useDeferredValue } from "react";
import type { RehearsalSummary, Verdict } from "@rehearsal/api-client";
import {
  Alert,
  Bone,
  Button,
  buttonVariants,
  EmptyState,
  PlayCircleIcon,
  PlusIcon,
  SearchInput,
  SegmentedControl,
  Sparkline,
  StatCard,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@rehearsal/ui";
import { keepPreviousData, useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { Link, useSearchParams } from "react-router";
import { api } from "@/lib/api";
import { ago, count, duration, exactTime } from "@/lib/format";
import { Page } from "@/lib/page";
import { isActive, StatusBadge } from "@/lib/status-badge";
import { ForMembers } from "@/lib/use-me";

const filters = [
  { value: "all", label: "All" },
  { value: "dangerous", label: "Dangerous" },
  { value: "risky", label: "Risky" },
  { value: "safe", label: "Safe" },
];

const newButton = (
  <ForMembers>
    <Link to="/rehearsals/new" className={buttonVariants()}>
      <PlusIcon size={16} />
      New rehearsal
    </Link>
  </ForMembers>
);

export function RehearsalsPage() {
  // The filter lives in the address, so a link or the back button brings it back.
  const [params, setParams] = useSearchParams();
  const search = params.get("search") ?? "";
  const verdict = filters.find((f) => f.value === params.get("verdict"))?.value ?? "all";
  const change = (name: string, value: string) =>
    setParams(
      (old) => {
        const next = new URLSearchParams(old);
        if (value && value !== "all") next.set(name, value);
        else next.delete(name);
        return next;
      },
      { replace: true },
    );

  const query = {
    search: useDeferredValue(search) || undefined,
    verdict: verdict === "all" ? undefined : (verdict as Verdict),
  };
  const list = useInfiniteQuery({
    queryKey: ["rehearsals", query],
    queryFn: ({ pageParam, signal }) =>
      api.listRehearsals({ ...query, before: pageParam, limit: 20 }, signal),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (page) => page.next,
    placeholderData: keepPreviousData,
    // Look often while something is running, and now and then for the work of others.
    refetchInterval: ({ state }) =>
      state.data?.pages.some((p) => p.items.some((r) => isActive(r.status))) ? 2_000 : 15_000,
  });
  const rows = list.data?.pages.flatMap((p) => p.items) ?? [];
  const filtered = Boolean(query.search ?? query.verdict);

  if (list.isSuccess && rows.length === 0 && !filtered) {
    return (
      <Page
        title="Rehearsals"
        description="Every migration your team has tested before production."
      >
        <section className="flex min-h-[460px] items-center justify-center rounded-2xl border border-border bg-surface">
          <EmptyState
            icon={<PlayCircleIcon size={32} />}
            title="No rehearsals yet"
            description="Paste a migration to see what it would block. Your first run takes about a minute."
            actions={newButton}
          />
        </section>
      </Page>
    );
  }

  return (
    <Page
      title="Rehearsals"
      description="Every migration your team has tested before production."
      actions={newButton}
    >
      <Stats />
      <section className="overflow-hidden rounded-2xl border border-border bg-surface">
        <div className="flex flex-wrap items-center gap-3 p-4">
          <SearchInput
            className="sm:max-w-[360px]"
            placeholder="Search migrations"
            aria-label="Search migrations"
            value={search}
            onValueChange={(value) => change("search", value)}
          />
          <SegmentedControl
            aria-label="Filter by verdict"
            options={filters}
            defaultValue="all"
            value={verdict}
            onValueChange={(value) => change("verdict", value)}
            className="max-w-full overflow-x-auto"
          />
        </div>
        {list.error ? (
          <div className="px-4 pb-4">
            <Alert tone="danger" title="The list could not be loaded">
              {list.error.message}
            </Alert>
          </div>
        ) : null}
        <Rows rows={rows} loading={list.isPending} />
        {list.isSuccess && rows.length === 0 ? (
          <div className="border-t border-border py-12">
            <EmptyState
              title="Nothing matches"
              description="Try another name, or a different verdict."
              actions={
                <Button variant="outline" onClick={() => setParams({}, { replace: true })}>
                  Clear the filter
                </Button>
              }
            />
          </div>
        ) : null}
        {list.hasNextPage ? (
          <div className="flex justify-center border-t border-border p-3">
            <Button
              variant="ghost"
              disabled={list.isFetchingNextPage}
              onClick={() => void list.fetchNextPage()}
            >
              Show older ones
            </Button>
          </div>
        ) : null}
      </section>
    </Page>
  );
}

function Stats() {
  const { data } = useQuery({
    queryKey: ["rehearsals", "stats"],
    queryFn: ({ signal }) => api.rehearsalStats(signal),
    refetchInterval: 15_000,
  });
  const waiting = <Bone className="h-9 w-16" />;
  return (
    <div className="grid grid-cols-2 gap-3 sm:gap-4 xl:grid-cols-4">
      <StatCard
        label="Rehearsals"
        value={data ? count(data.total) : waiting}
        hint="in the last 30 days"
        chart={
          data && data.total > 0 ? (
            <Sparkline data={data.perDay.slice(-14)} width={72} className="hidden sm:block" />
          ) : null
        }
      />
      <StatCard
        label="Dangerous migrations caught"
        value={data ? count(data.dangerous) : waiting}
        hint="in the last 30 days"
      />
      <StatCard
        label="Longest blocked request"
        value={data ? (data.longestWaitMs > 0 ? duration(data.longestWaitMs) : "None") : waiting}
        hint={data?.longestWaitMs ? data.longestWaitName : "in the last 30 days"}
      />
      <StatCard
        label="Median run time"
        value={data ? (data.medianMs > 0 ? duration(data.medianMs) : "None") : waiting}
        hint="from start to verdict"
      />
    </div>
  );
}

const waitColors: Partial<Record<Verdict, string>> = {
  dangerous: "text-danger",
  risky: "text-warning",
};

function Rows({ rows, loading }: { rows: RehearsalSummary[]; loading: boolean }) {
  if (loading) {
    return (
      <div role="status" className="flex flex-col gap-5 border-t border-border p-5">
        <span className="sr-only">Loading rehearsals</span>
        {[70, 55, 62, 48].map((width) => (
          <Bone key={width} className="h-4" style={{ width: `${width}%` }} />
        ))}
      </div>
    );
  }
  if (rows.length === 0) return null;
  const wide = "hidden md:table-cell";
  return (
    <Table withBorder={false} highlightOnHover wrapperClassName="border-t border-border">
      <TableHead>
        <TableRow className="bg-surface-raised">
          <TableHeader className="pl-5">Migration</TableHeader>
          <TableHeader className="text-right">Longest wait</TableHeader>
          <TableHeader>Verdict</TableHeader>
          <TableHeader className={`text-right ${wide}`}>Took</TableHeader>
          <TableHeader className={wide}>Started</TableHeader>
        </TableRow>
      </TableHead>
      <TableBody>
        {rows.map((r) => (
          // The link covers the whole row, so there is one target for a mouse and one
          // stop for the keyboard.
          <TableRow key={r.id} className="relative">
            <TableCell className="pl-5">
              <Link
                to={`/rehearsals/${r.id}`}
                className="font-mono text-[13px] font-medium [overflow-wrap:anywhere] after:absolute after:inset-0"
              >
                {r.name}
              </Link>
              <div className="mt-0.5 text-xs text-subtle">
                {r.project}
                {r.pullRequest ? ` #${r.pullRequest.number}` : ""}
                <span className="md:hidden">
                  {r.project ? ", " : ""}
                  {ago(r.createdAt)}
                </span>
              </div>
            </TableCell>
            <TableCell
              className={`text-right font-mono text-[13px] whitespace-nowrap ${(r.verdict && waitColors[r.verdict]) ?? "text-muted"}`}
            >
              {r.longestWaitMs > 0 ? duration(r.longestWaitMs) : "–"}
            </TableCell>
            <TableCell>
              <StatusBadge status={r.status} verdict={r.verdict} />
            </TableCell>
            <TableCell
              className={`text-right font-mono text-[13px] whitespace-nowrap text-muted ${wide}`}
            >
              {r.startedAt && r.finishedAt
                ? duration(Date.parse(r.finishedAt) - Date.parse(r.startedAt))
                : "–"}
            </TableCell>
            <TableCell className={`whitespace-nowrap text-muted ${wide}`}>
              <time dateTime={r.createdAt} title={exactTime(r.createdAt)}>
                {ago(r.createdAt)}
              </time>
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}
