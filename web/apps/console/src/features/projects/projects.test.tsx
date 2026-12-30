import type { Project, ProjectSummary } from "@rehearsal/api-client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { NewProjectPage, ProjectPage, ProjectsPage } from ".";

const settings = {
  postgresVersion: 16,
  rows: 1_000_000,
  trafficRate: 300,
  oneTransaction: true,
  safer: true,
  twoSizes: false,
  slowQuerySeconds: 0,
  tableSizes: {},
  riskyMs: 200,
  dangerousMs: 1_000,
};
const schema = { number: 1, tables: 4, size: 1_800, createdAt: "2026-12-26T10:00:00Z" };
const project: Project = {
  id: "p1",
  name: "storefront",
  createdAt: "2026-12-26T10:00:00Z",
  settings,
  schemas: [{ ...schema, uploadedBy: "Asha Rao" }],
};
const summary: ProjectSummary = {
  id: "p1",
  name: "storefront",
  createdAt: project.createdAt,
  settings,
  schema,
  rehearsals: 12,
  last: {
    id: "r1",
    name: "add_index",
    status: "finished",
    verdict: "dangerous",
    createdAt: "2026-12-26T11:00:00Z",
  },
};

let requests: { method: string; path: string; body?: unknown }[];
let answer: (method: string, path: string, body: unknown) => Response;

beforeEach(() => {
  requests = [];
  vi.stubGlobal("fetch", async (request: Request) => {
    const path = new URL(request.url).pathname.replace("/api/v1", "");
    const text = await request.text();
    const body: unknown = text ? JSON.parse(text) : undefined;
    requests.push({ method: request.method, path, body });
    return answer(request.method, path, body);
  });
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  );
});
afterEach(cleanup);

function open(address: string) {
  const router = createMemoryRouter(
    [
      { path: "/projects", element: <ProjectsPage /> },
      { path: "/projects/new", element: <NewProjectPage /> },
      { path: "/projects/:id", element: <ProjectPage /> },
    ],
    { initialEntries: [address] },
  );
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return router;
}

test("shows each project with its last rehearsal", async () => {
  answer = () => Response.json({ items: [summary] });
  open("/projects");
  const link = await screen.findByRole("link", { name: "storefront" });
  expect(link.getAttribute("href")).toBe("/projects/p1");
  expect(screen.getByText("PostgreSQL 16, 4 tables")).toBeTruthy();
  expect(screen.getByText("add_index")).toBeTruthy();
  expect(screen.getByText("Dangerous")).toBeTruthy();
});

test("creates a project, and explains what is wrong with a schema", async () => {
  let good = false;
  answer = (method, path) => {
    if (path === "/rehearsals") return Response.json({ items: [] });
    if (method === "POST" && !good)
      return Response.json(
        { code: "invalid_schema", detail: "The file contains rows of data." },
        { status: 400 },
      );
    return Response.json(project, { status: method === "POST" ? 201 : 200 });
  };
  const router = open("/projects/new");
  fireEvent.change(await screen.findByLabelText("Project name"), {
    target: { value: "storefront" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Paste it" }));
  fireEvent.change(screen.getByLabelText("Edit schema.sql"), {
    target: { value: "CREATE TABLE a (n int);" },
  });
  const submit = screen.getByRole("button", { name: "Create project" });
  fireEvent.click(submit);
  expect(await screen.findByText("The file contains rows of data.")).toBeTruthy();

  good = true;
  fireEvent.click(submit);
  await waitFor(() => expect(router.state.location.pathname).toBe("/projects/p1"));
  const sent = requests.findLast((r) => r.method === "POST")!;
  expect(sent.body).toMatchObject({ name: "storefront", schemaSql: "CREATE TABLE a (n int);" });
});

test("saves changed settings, and only then", async () => {
  answer = (method, path, body) => {
    if (path === "/rehearsals") return Response.json({ items: [] });
    return Response.json(method === "PATCH" ? { ...project, ...(body as object) } : project);
  };
  open("/projects/p1");
  const saved = await screen.findByRole("button", { name: "Saved" });
  expect(saved.hasAttribute("disabled")).toBe(true);
  expect(screen.getByRole("link", { name: "New rehearsal" }).getAttribute("href")).toBe(
    "/rehearsals/new?project=p1",
  );
  fireEvent.click(screen.getByRole("switch", { name: /Run in one transaction/ }));
  fireEvent.change(screen.getByRole("spinbutton", { name: /Risky from/ }), {
    target: { value: "350" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Save changes" }));
  expect(await screen.findByRole("button", { name: "Saved" })).toBeTruthy();
  expect(requests.find((r) => r.method === "PATCH")!.body).toEqual({
    name: "storefront",
    settings: { ...settings, oneTransaction: false, riskyMs: 350 },
  });
});

test("asks before it deletes a project", async () => {
  answer = (method, path) => {
    if (method === "DELETE") return new Response(null, { status: 204 });
    return Response.json(path === "/projects/p1" ? project : { items: [] });
  };
  const router = open("/projects/p1");
  fireEvent.click(await screen.findByRole("button", { name: "Delete project" }));
  expect(requests.some((r) => r.method === "DELETE")).toBe(false);
  const dialog = await screen.findByRole("dialog");
  fireEvent.click(within(dialog).getByRole("button", { name: "Delete project" }));
  await waitFor(() => expect(router.state.location.pathname).toBe("/projects"));
  expect(requests.some((r) => r.method === "DELETE" && r.path === "/projects/p1")).toBe(true);
});

const quiet = (path: string) => {
  if (path === "/rehearsals") return Response.json({ items: [] });
  return path === "/projects/p1" ? Response.json(project) : undefined;
};

test("says what is missing before a repository can be connected", async () => {
  answer = (_, path) => quiet(path) ?? Response.json({ available: false, repositories: [] });
  open("/projects/p1");
  expect(await screen.findByText("This server is not connected to GitHub yet")).toBeTruthy();
  cleanup();
  const installUrl = "https://github.com/apps/x/installations/new";
  answer = (_, path) =>
    quiet(path) ?? Response.json({ available: true, installUrl, repositories: [] });
  open("/projects/p1");
  const link = await screen.findByRole("link", { name: /Choose repositories at GitHub/ });
  expect(link.getAttribute("href")).toBe(installUrl);
});

test("changes and disconnects a repository", async () => {
  const repository = { id: 70, name: "asha/storefront", folder: "db", failDangerous: true };
  const connected = { ...project, repository: { ...repository, problem: "GitHub says no." } };
  answer = (method, path, body) => {
    if (method === "PUT")
      return Response.json({ ...project, repository: { ...repository, ...(body as object) } });
    if (method === "DELETE") return Response.json(project);
    if (path === "/projects/p1") return Response.json(connected);
    return (
      quiet(path) ??
      Response.json({
        available: true,
        repositories: [{ id: 70, name: "asha/storefront", private: true }],
      })
    );
  };
  open("/projects/p1");
  expect(await screen.findByText("GitHub says no.")).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Change" }));
  fireEvent.change(await screen.findByLabelText("Migrations folder"), {
    target: { value: "sql" },
  });
  fireEvent.click(screen.getByRole("switch", { name: /Fail the check/ }));
  const card = screen.getByRole("heading", { name: "Pull requests" }).closest("section")!;
  fireEvent.click(within(card).getByRole("button", { name: "Save changes" }));
  expect(await screen.findByText("sql")).toBeTruthy();
  expect(requests.find((r) => r.method === "PUT")).toEqual({
    method: "PUT",
    path: "/projects/p1/repository",
    body: { repositoryId: 70, folder: "sql", failDangerous: false },
  });
  fireEvent.click(screen.getByRole("button", { name: "Change" }));
  fireEvent.click(await screen.findByRole("button", { name: "Disconnect" }));
  expect(await screen.findByRole("button", { name: "Connect" })).toBeTruthy();
});
