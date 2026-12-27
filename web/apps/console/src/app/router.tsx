import { createBrowserRouter } from "react-router";
import { ProjectsPage } from "@/features/projects";
import { NewRehearsalPage, RehearsalPage, RehearsalsPage } from "@/features/rehearsals";
import { RequireAccount, SignInPage } from "@/features/account";
import { SystemPage } from "@/features/system";
import { NotFoundPage } from "./not-found";
import { Shell } from "./shell";

export const router = createBrowserRouter([
  { path: "sign-in", element: <SignInPage /> },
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
      { path: "system", element: <SystemPage /> },
      { path: "*", element: <NotFoundPage /> },
    ],
  },
]);
