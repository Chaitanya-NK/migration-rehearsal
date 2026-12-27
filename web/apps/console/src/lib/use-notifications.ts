import { useQuery } from "@tanstack/react-query";
import { api } from "./api";

/** What this person gets an email about, and whether the server can send any. */
export const useNotifications = () =>
  useQuery({
    queryKey: ["notifications"],
    queryFn: ({ signal }) => api.notifications(signal),
    staleTime: 60_000,
  });
