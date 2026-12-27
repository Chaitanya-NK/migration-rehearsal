import type { ReactNode } from "react";
import { ApiError } from "@rehearsal/api-client";
import { Button, EmptyState, Spinner } from "@rehearsal/ui";
import { Navigate, useLocation } from "react-router";
import { useMe } from "@/lib/use-me";

/** Shows its children to people who are signed in, and sends others to the sign-in page. */
export function RequireAccount({ children }: { children: ReactNode }) {
  const { data, error, refetch, isFetching } = useMe();
  const { pathname, search } = useLocation();

  if (error instanceof ApiError && error.status === 401) {
    const here = pathname + search;
    const next = here === "/" ? "" : `?next=${encodeURIComponent(here)}`;
    return <Navigate to={`/sign-in${next}`} replace />;
  }
  if (data) return children;
  return (
    <div className="flex min-h-dvh items-center justify-center bg-background p-4 text-sm text-foreground">
      {error ? (
        <EmptyState
          title="The server does not answer"
          description={error.message}
          actions={
            <Button disabled={isFetching} onClick={() => void refetch()}>
              Try again
            </Button>
          }
        />
      ) : (
        <Spinner size="lg" label="Loading" />
      )}
    </div>
  );
}
