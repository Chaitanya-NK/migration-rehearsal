import { createBrowserRouter } from "react-router";
import { ProjectsPage } from "@/features/projects";
import { RehearsalsPage } from "@/features/rehearsals";
import { SystemPage } from "@/features/system";
import { NotFoundPage } from "./not-found";
import { Shell } from "./shell";

export const router = createBrowserRouter([
  {
    element: <Shell />,
    children: [
      { index: true, element: <RehearsalsPage /> },
      { path: "projects", element: <ProjectsPage /> },
      { path: "system", element: <SystemPage /> },
      { path: "*", element: <NotFoundPage /> },
    ],
  },
]);
