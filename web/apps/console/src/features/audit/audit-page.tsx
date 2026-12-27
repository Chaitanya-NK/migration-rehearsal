import { useDeferredValue, useState } from "react";
import {
  Alert,
  Button,
  EmptyState,
  SearchInput,
  Spinner,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@rehearsal/ui";
import { keepPreviousData, useInfiniteQuery } from "@tanstack/react-query";
import { api } from "@/lib/api";
import { ago, exactTime } from "@/lib/format";
import { Page } from "@/lib/page";

/** Who changed what. Only owners can open it. */
export function AuditPage() {
  const [text, setText] = useState("");
  const search = useDeferredValue(text) || undefined;
  const list = useInfiniteQuery({
    queryKey: ["audit", search],
    queryFn: ({ pageParam, signal }) =>
      api.auditEvents({ search, before: pageParam, limit: 30 }, signal),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (page) => page.next,
    placeholderData: keepPreviousData,
    refetchInterval: 30_000,
  });
  const events = list.data?.pages.flatMap((page) => page.items) ?? [];
  const wide = "hidden md:table-cell";
  return (
    <Page title="Audit log" description="Who changed what. We keep it for 12 months.">
      {list.error ? (
        <Alert tone="danger" title="The log could not be loaded">
          {list.error.message}
        </Alert>
      ) : null}
      {list.isPending ? <Spinner size="sm" label="Loading the log" /> : null}
      {list.data ? (
        <section className="overflow-hidden rounded-2xl border border-border bg-surface">
          <div className="p-4">
            <SearchInput
              className="sm:max-w-[360px]"
              placeholder="Search events"
              aria-label="Search events"
              value={text}
              onValueChange={setText}
            />
          </div>
          {events.length > 0 ? (
            <Table withBorder={false}>
              <TableHead>
                <TableRow className="bg-surface-raised">
                  <TableHeader className="pl-5">Event</TableHeader>
                  <TableHeader className={wide}>Target</TableHeader>
                  <TableHeader>Person</TableHeader>
                  <TableHeader className={wide}>Time</TableHeader>
                </TableRow>
              </TableHead>
              <TableBody>
                {events.map(({ id, action, target, person, token, at }) => (
                  <TableRow key={id}>
                    <TableCell className="pl-5 align-top">
                      <div className="font-medium">{action}</div>
                      <div className="text-xs text-subtle [overflow-wrap:anywhere] md:hidden">
                        {target}, {ago(at)}
                      </div>
                    </TableCell>
                    <TableCell className={`${wide} align-top [overflow-wrap:anywhere]`}>
                      {target}
                    </TableCell>
                    <TableCell className="align-top">
                      {person}
                      {token ? (
                        <div className="text-xs text-subtle">with the token {token}</div>
                      ) : null}
                    </TableCell>
                    <TableCell className={`${wide} align-top whitespace-nowrap text-muted`}>
                      <time dateTime={at}>{exactTime(at)}</time>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          ) : (
            <div className="border-t border-border py-12">
              <EmptyState
                title={search ? "Nothing matches" : "Nothing has happened yet"}
                description={
                  search
                    ? "Try a name, or a word such as schema."
                    : "The next change by anybody in the team appears here."
                }
              />
            </div>
          )}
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
      ) : null}
    </Page>
  );
}
