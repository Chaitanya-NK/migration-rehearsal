import type { Rehearsal } from "@rehearsal/api-client";
import { useQuery } from "@tanstack/react-query";
import { api } from "@/lib/api";

/** The report of a rehearsal, as soon as it is finished. */
export function useReport(rehearsal?: Rehearsal) {
  return useQuery({
    queryKey: ["report", rehearsal?.id],
    queryFn: ({ signal }) => api.report(rehearsal!.id, signal),
    enabled: rehearsal?.status === "finished",
    staleTime: Infinity, // a report never changes
  });
}
