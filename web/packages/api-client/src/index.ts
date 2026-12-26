import createClient, { type ClientOptions } from "openapi-fetch";
import type { components, paths } from "./schema.gen";

export type SystemStatus = components["schemas"]["SystemStatus"];
export type SystemComponent = components["schemas"]["SystemComponent"];
export type ComponentState = components["schemas"]["ComponentState"];
export type NewRehearsal = components["schemas"]["NewRehearsal"];
export type Rehearsal = components["schemas"]["Rehearsal"];
export type RehearsalPage = components["schemas"]["RehearsalPage"];
export type RehearsalStats = components["schemas"]["RehearsalStats"];
export type RehearsalStatus = components["schemas"]["RehearsalStatus"];
export type RehearsalSummary = components["schemas"]["RehearsalSummary"];
export type Report = components["schemas"]["Report"];
export type Verdict = components["schemas"]["Verdict"];
export type RehearsalQuery = NonNullable<paths["/api/v1/rehearsals"]["get"]["parameters"]["query"]>;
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
    listRehearsals: async (query: RehearsalQuery, signal?: AbortSignal) =>
      unwrap<RehearsalPage>(await http.GET("/api/v1/rehearsals", { params: { query }, signal })),
    rehearsalStats: async (signal?: AbortSignal) =>
      unwrap<RehearsalStats>(await http.GET("/api/v1/rehearsal-stats", { signal })),
    createRehearsal: async (body: NewRehearsal) =>
      unwrap<Rehearsal>(await http.POST("/api/v1/rehearsals", { body })),
    rehearsal: async (id: string, signal?: AbortSignal) =>
      unwrap<Rehearsal>(
        await http.GET("/api/v1/rehearsals/{id}", { params: { path: { id } }, signal }),
      ),
    cancelRehearsal: async (id: string) =>
      unwrap<Rehearsal>(
        await http.POST("/api/v1/rehearsals/{id}/cancel", { params: { path: { id } } }),
      ),
    report: async (id: string, signal?: AbortSignal) =>
      unwrap<Report>(
        await http.GET("/api/v1/rehearsals/{id}/report", { params: { path: { id } }, signal }),
      ),
  };
}

export type ApiClient = ReturnType<typeof createApiClient>;
