import { useQuery } from "@tanstack/react-query";
import { api } from "@/lib/api";

/** Whoever is signed in. */
export const useMe = () =>
  useQuery({ queryKey: ["me"], queryFn: ({ signal }) => api.me(signal), staleTime: 5 * 60_000 });
