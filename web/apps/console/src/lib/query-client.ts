import { ApiError } from "@rehearsal/api-client";
import { MutationCache, QueryCache, QueryClient } from "@tanstack/react-query";

const signedOut = (error: unknown) => error instanceof ApiError && error.status === 401;

/** A session can end while somebody works. Whatever notices it first asks who is signed in. */
export function createQueryClient() {
  const client: QueryClient = new QueryClient({
    queryCache: new QueryCache({
      onError: (error, query) => {
        if (signedOut(error) && query.queryKey[0] !== "me") forgetMe();
      },
    }),
    mutationCache: new MutationCache({
      onError: (error) => {
        if (signedOut(error)) forgetMe();
      },
    }),
    defaultOptions: { queries: { retry: (times, error) => times < 1 && !signedOut(error) } },
  });
  const forgetMe = () => void client.invalidateQueries({ queryKey: ["me"] });
  return client;
}
