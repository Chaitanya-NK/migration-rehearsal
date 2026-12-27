import createClient, { type ClientOptions } from "openapi-fetch";
import type { components, paths } from "./schema.gen";

export type SystemStatus = components["schemas"]["SystemStatus"];
export type SystemComponent = components["schemas"]["SystemComponent"];
export type ComponentState = components["schemas"]["ComponentState"];
export type Growth = components["schemas"]["Growth"];
export type Invitation = components["schemas"]["Invitation"];
export type InvitationLink = components["schemas"]["InvitationLink"];
export type InvitationView = components["schemas"]["InvitationView"];
export type NewInvitation = components["schemas"]["NewInvitation"];
export type Role = components["schemas"]["Role"];
export type Team = components["schemas"]["Team"];
export type TeamMember = components["schemas"]["TeamMember"];
export type ApiToken = components["schemas"]["ApiToken"];
export type AuditPage = components["schemas"]["AuditPage"];
export type CreatedToken = components["schemas"]["CreatedToken"];
export type NewToken = components["schemas"]["NewToken"];
export type TeamSettings = components["schemas"]["TeamSettings"];
export type Notifications = components["schemas"]["Notifications"];
export type NotificationsChange = components["schemas"]["NotificationsChange"];
export type Hint = components["schemas"]["Hint"];
export type Me = components["schemas"]["Me"];
export type NewProject = components["schemas"]["NewProject"];
export type NewRehearsal = components["schemas"]["NewRehearsal"];
export type Project = components["schemas"]["Project"];
export type ProjectChange = components["schemas"]["ProjectChange"];
export type ProjectSchema = components["schemas"]["ProjectSchema"];
export type ProjectSummary = components["schemas"]["ProjectSummary"];
export type Connection = components["schemas"]["Connection"];
export type NewConnection = components["schemas"]["NewConnection"];
export type PullRequest = components["schemas"]["PullRequest"];
export type RepositoryChoice = components["schemas"]["RepositoryChoice"];
export type Rehearsal = components["schemas"]["Rehearsal"];
export type RehearsalEvent = components["schemas"]["RehearsalEvent"];
export type RehearsalPage = components["schemas"]["RehearsalPage"];
export type RehearsalSettings = components["schemas"]["RehearsalSettings"];
export type RehearsalStage = components["schemas"]["RehearsalStage"];
export type RehearsalStats = components["schemas"]["RehearsalStats"];
export type RehearsalStatus = components["schemas"]["RehearsalStatus"];
export type RehearsalSummary = components["schemas"]["RehearsalSummary"];
export type Report = components["schemas"]["Report"];
export type SignInOptions = components["schemas"]["SignInOptions"];
export type SaferVersion = components["schemas"]["SaferVersion"];
export type Verdict = components["schemas"]["Verdict"];
export type AuditQuery = NonNullable<paths["/api/v1/audit"]["get"]["parameters"]["query"]>;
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

/** For answers without a body. */
function check({ error, response }: Result<unknown>): void {
  if (!response.ok) unwrap({ error, response });
}

export type Watcher = {
  onEvent: (event: RehearsalEvent) => void;
  /** The rehearsal is over, and nothing more will come. */
  onEnd: () => void;
  onConnection: (connected: boolean) => void;
};

const reconnectMs = 2_000;

/** Follows a rehearsal live. Returns a function that stops it. */
function watch(address: string, { onEvent, onEnd, onConnection }: Watcher): () => void {
  let source: EventSource;
  let timer: ReturnType<typeof setTimeout> | undefined;
  const connect = () => {
    source = new EventSource(address);
    source.onopen = () => onConnection(true);
    source.onmessage = (message: MessageEvent<string>) =>
      onEvent(JSON.parse(message.data) as RehearsalEvent);
    source.addEventListener("end", () => {
      source.close();
      onEnd();
    });
    source.onerror = () => {
      onConnection(false);
      // A browser repeats a broken connection by itself, but gives up after an error page.
      if (source.readyState === EventSource.CLOSED) timer = setTimeout(connect, reconnectMs);
    };
  };
  connect();
  return () => {
    clearTimeout(timer);
    source.close();
  };
}

export function createApiClient(options: ClientOptions = {}) {
  const http = createClient<paths>(options);
  return {
    me: async (signal?: AbortSignal) => unwrap<Me>(await http.GET("/api/v1/me", { signal })),
    signInOptions: async (signal?: AbortSignal) =>
      unwrap<SignInOptions>(await http.GET("/api/v1/auth", { signal })),
    signInLocally: async () => check(await http.POST("/api/v1/auth/local")),
    signOut: async () => check(await http.POST("/api/v1/auth/sign-out")),
    switchTeam: async (id: string) =>
      check(await http.PUT("/api/v1/me/organization", { body: { id } })),
    team: async (signal?: AbortSignal) => unwrap<Team>(await http.GET("/api/v1/team", { signal })),
    notifications: async (signal?: AbortSignal) =>
      unwrap<Notifications>(await http.GET("/api/v1/me/notifications", { signal })),
    changeNotifications: async (body: NotificationsChange) =>
      unwrap<Notifications>(await http.PATCH("/api/v1/me/notifications", { body })),
    teamSettings: async (signal?: AbortSignal) =>
      unwrap<TeamSettings>(await http.GET("/api/v1/team/settings", { signal })),
    changeTeamSettings: async (body: Partial<TeamSettings>) =>
      unwrap<TeamSettings>(await http.PATCH("/api/v1/team/settings", { body })),
    deleteTeam: async (name: string) =>
      check(await http.DELETE("/api/v1/team", { body: { name } })),
    changeRole: async (id: string, role: Role) =>
      check(
        await http.PATCH("/api/v1/team/members/{id}", {
          params: { path: { id } },
          body: { role },
        }),
      ),
    removeMember: async (id: string) =>
      check(await http.DELETE("/api/v1/team/members/{id}", { params: { path: { id } } })),
    invite: async (body: NewInvitation) =>
      unwrap<InvitationLink>(await http.POST("/api/v1/team/invitations", { body })),
    revokeInvitation: async (id: string) =>
      check(await http.DELETE("/api/v1/team/invitations/{id}", { params: { path: { id } } })),
    invitation: async (token: string, signal?: AbortSignal) =>
      unwrap<InvitationView>(
        await http.POST("/api/v1/invitations/look", { body: { token }, signal }),
      ),
    acceptInvitation: async (token: string) =>
      check(await http.POST("/api/v1/invitations/accept", { body: { token } })),
    tokens: async (signal?: AbortSignal) =>
      unwrap<{ items: ApiToken[] }>(await http.GET("/api/v1/tokens", { signal })).items,
    createToken: async (body: NewToken) =>
      unwrap<CreatedToken>(await http.POST("/api/v1/tokens", { body })),
    revokeToken: async (id: string) =>
      check(await http.DELETE("/api/v1/tokens/{id}", { params: { path: { id } } })),
    auditEvents: async (query: AuditQuery, signal?: AbortSignal) =>
      unwrap<AuditPage>(await http.GET("/api/v1/audit", { params: { query }, signal })),
    systemStatus: async (signal?: AbortSignal) =>
      unwrap<SystemStatus>(await http.GET("/api/v1/system", { signal })),
    hints: async (migrationSql: string, oneTransaction: boolean, signal?: AbortSignal) =>
      unwrap<{ hints: Hint[] }>(
        await http.POST("/api/v1/hints", { body: { migrationSql, oneTransaction }, signal }),
      ).hints,
    listProjects: async (signal?: AbortSignal) =>
      unwrap<{ items: ProjectSummary[] }>(await http.GET("/api/v1/projects", { signal })).items,
    project: async (id: string, signal?: AbortSignal) =>
      unwrap<Project>(
        await http.GET("/api/v1/projects/{id}", { params: { path: { id } }, signal }),
      ),
    createProject: async (body: NewProject) =>
      unwrap<Project>(await http.POST("/api/v1/projects", { body })),
    updateProject: async (id: string, body: ProjectChange) =>
      unwrap<Project>(
        await http.PATCH("/api/v1/projects/{id}", { params: { path: { id } }, body }),
      ),
    uploadSchema: async (id: string, sql: string) =>
      unwrap<Project>(
        await http.POST("/api/v1/projects/{id}/schemas", {
          params: { path: { id } },
          body: { sql },
        }),
      ),
    deleteProject: async (id: string) =>
      check(await http.DELETE("/api/v1/projects/{id}", { params: { path: { id } } })),
    repositories: async (signal?: AbortSignal) =>
      unwrap<RepositoryChoice>(await http.GET("/api/v1/repositories", { signal })),
    connectRepository: async (id: string, body: NewConnection) =>
      unwrap<Project>(
        await http.PUT("/api/v1/projects/{id}/repository", { params: { path: { id } }, body }),
      ),
    disconnectRepository: async (id: string) =>
      unwrap<Project>(
        await http.DELETE("/api/v1/projects/{id}/repository", { params: { path: { id } } }),
      ),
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
    rehearseSafer: async (id: string) =>
      unwrap<Rehearsal>(
        await http.POST("/api/v1/rehearsals/{id}/safer", { params: { path: { id } } }),
      ),
    watchRehearsal: (id: string, watcher: Watcher) =>
      watch(`${options.baseUrl ?? ""}/api/v1/rehearsals/${encodeURIComponent(id)}/events`, watcher),
    report: async (id: string, signal?: AbortSignal) =>
      unwrap<Report>(
        await http.GET("/api/v1/rehearsals/{id}/report", { params: { path: { id } }, signal }),
      ),
  };
}

export type ApiClient = ReturnType<typeof createApiClient>;
