import { createBrowserRouter } from "react-router";
import { NewProjectPage, ProjectPage, ProjectsPage } from "@/features/projects";
import { NewRehearsalPage, RehearsalPage, RehearsalsPage } from "@/features/rehearsals";
import { InvitationPage, RequireAccount, SignInPage } from "@/features/account";
import { AuditPage } from "@/features/audit";
import { TokensPage } from "@/features/tokens";
import { TeamPage } from "@/features/team";
import { SettingsPage } from "@/features/settings";
import { SystemPage } from "@/features/system";
import { NotFoundPage } from "./not-found";
import { Shell } from "./shell";

export const router = createBrowserRouter([
  { path: "sign-in", element: <SignInPage /> },
  {
    path: "sample/:version?",
    // Most people never open it, so they do not load it either.
    lazy: async () => ({
      Component: (await import("@/features/rehearsals/sample-page")).SamplePage,
    }),
  },
  { path: "invite/:token", element: <InvitationPage /> },
  {
    element: (
      <RequireAccount>
        <Shell />
      </RequireAccount>
    ),
    children: [
      { index: true, element: <RehearsalsPage /> },
      { path: "rehearsals/new", element: <NewRehearsalPage /> },
      { path: "rehearsals/:id", element: <RehearsalPage /> },
      { path: "projects", element: <ProjectsPage /> },
      { path: "projects/new", element: <NewProjectPage /> },
      { path: "projects/:id", element: <ProjectPage /> },
      { path: "team", element: <TeamPage /> },
      { path: "tokens", element: <TokensPage /> },
      { path: "audit", element: <AuditPage /> },
      { path: "settings", element: <SettingsPage /> },
      { path: "system", element: <SystemPage /> },
      { path: "*", element: <NotFoundPage /> },
    ],
  },
]);
