import type { Rehearsal } from "@rehearsal/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "@/lib/api";
import { isActive } from "@/lib/status-badge";

/** The rehearsal of the safer version, if there is one, and a way to start it. */
export function useSafer(original: Rehearsal) {
  const { id, saferId } = original;
  const queryClient = useQueryClient();
  const { data: safer, isLoading } = useQuery({
    queryKey: ["rehearsal", saferId],
    queryFn: ({ signal }) => api.rehearsal(saferId!, signal),
    enabled: saferId !== undefined,
    refetchInterval: ({ state }) => (!state.data || isActive(state.data.status) ? 2_000 : false),
  });
  const start = useMutation({
    mutationFn: () => api.rehearseSafer(id),
    onSuccess: (created) => {
      queryClient.setQueryData(["rehearsal", created.id], created);
      queryClient.setQueryData(["rehearsal", id], { ...original, saferId: created.id });
    },
  });
  return { safer, isLoading, start };
}
