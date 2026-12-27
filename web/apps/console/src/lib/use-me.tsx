import type { ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { api } from "./api";

/** Whoever is signed in. */
export const useMe = () =>
  useQuery({ queryKey: ["me"], queryFn: ({ signal }) => api.me(signal), staleTime: 5 * 60_000 });

type ForProps = { children: ReactNode };

/**
 * Hides what a viewer cannot use. This is only polite, because the server checks
 * every request.
 */
export function ForMembers({ children }: ForProps) {
  return useMe().data?.role === "viewer" ? null : children;
}

export function ForOwners({ children }: ForProps) {
  const role = useMe().data?.role;
  return role === "viewer" || role === "member" ? null : children;
}
