import createClient, { type ClientOptions } from "openapi-fetch";
import type { components, paths } from "./schema.gen";

export type SystemStatus = components["schemas"]["SystemStatus"];
export type SystemComponent = components["schemas"]["SystemComponent"];
export type ComponentState = components["schemas"]["ComponentState"];
export type Problem = components["schemas"]["Problem"];

/** An error that the API described, with a stable code and a request ID for support. */
export class ApiError extends Error {
  override readonly name = "ApiError";
  constructor(
    readonly status: number,
    readonly problem?: Problem,
  ) {
    super(problem?.detail ?? `The server answered ${status}.`);
  }
}

type Result<T> = { data?: T; error?: unknown; response: Response };

/** Returns the data, or throws an ApiError. */
function unwrap<T>({ data, error, response }: Result<T>): T {
  if (response.ok && data !== undefined) return data;
  const isProblem = typeof error === "object" && error !== null && "code" in error;
  throw new ApiError(response.status, isProblem ? (error as Problem) : undefined);
}

export function createApiClient(options: ClientOptions = {}) {
  const http = createClient<paths>(options);
  return {
    systemStatus: async (signal?: AbortSignal) =>
      unwrap<SystemStatus>(await http.GET("/api/v1/system", { signal })),
  };
}

export type ApiClient = ReturnType<typeof createApiClient>;
