import type { RehearsalPage, RehearsalStats, RehearsalSummary } from "@rehearsal/api-client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { NewRehearsalPage } from "./new-rehearsal-page";
import { RehearsalsPage } from "./rehearsals-page";

const stats: RehearsalStats = {
  total: 48,
  dangerous: 7,
  longestWaitMs: 8_412,
  longestWaitName: "add_orders_status_index",
  medianMs: 190_000,
  perDay: Array.from({ length: 30 }, (_, i) => i),
};

const row = (more: Partial<RehearsalSummary>): RehearsalSummary => ({
  id: "1",
  name: "add_orders_status_index",
  status: "finished",
  longestWaitMs: 0,
  createdAt: "2026-12-26T10:00:00Z",
  ...more,
});

let requests: Request[];
let answer: (request: Request) => Response;

beforeEach(() => {
  requests = [];
  vi.stubGlobal("fetch", (request: Request) => {
    requests.push(request.clone());
    return Promise.resolve(answer(request));
  });
  // jsdom has no layout, but the slider asks for one.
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

function open(path: string) {
  const router = createMemoryRouter(
    [
      { path: "/", element: <RehearsalsPage /> },
      { path: "/rehearsals/new", element: <NewRehearsalPage /> },
      { path: "/rehearsals/:id", element: <p>The rehearsal</p> },
    ],
    { initialEntries: [path] },
  );
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return router;
}

const list = (page: RehearsalPage) => (request: Request) =>
  Response.json(request.url.includes("rehearsal-stats") ? stats : page);

test("shows the numbers and one row for each rehearsal", async () => {
  answer = list({
    items: [
      row({ status: "running", id: "2", name: "split_address" }),
      row({ verdict: "dangerous", longestWaitMs: 8_412 }),
    ],
  });
  open("/");
  expect(await screen.findByText("3 m 10 s")).toBeTruthy();
  const [, running, dangerous] = await screen.findAllByRole("row");
  expect(within(running!).getByText("Running")).toBeTruthy();
  expect(within(dangerous!).getByText("8.4 s")).toBeTruthy();
  expect(within(dangerous!).getByRole("link").getAttribute("href")).toBe("/rehearsals/1");
});

test("keeps the filter in the address and sends it to the API", async () => {
  answer = list({ items: [] });
  const router = open("/?search=orders");
  expect(await screen.findByText("Nothing matches")).toBeTruthy();
  fireEvent.click(screen.getByRole("radio", { name: "Risky" }));
  await waitFor(() =>
    expect(requests.at(-1)!.url).toMatch(
      /search=orders.*verdict=risky|verdict=risky.*search=orders/,
    ),
  );
  expect(router.state.location.search).toBe("?search=orders&verdict=risky");
});

test("invites a new user to start", async () => {
  answer = list({ items: [] });
  open("/");
  expect(await screen.findByText("No rehearsals yet")).toBeTruthy();
});

const earlier = {
  ...row({ name: "earlier" }),
  schemaSql: "CREATE TABLE a (n int);",
  migrationSql: "DROP TABLE a;",
  settings: {
    postgresVersion: 16,
    rows: 1234,
    trafficRate: 300,
    oneTransaction: true,
    safer: false,
    twoSizes: true,
    slowQuerySeconds: 0,
    tableSizes: {},
    riskyMs: 200,
    dangerousMs: 1_000,
  },
};

test("runs an earlier rehearsal again with the same settings", async () => {
  answer = (request) =>
    request.method === "POST"
      ? Response.json({ ...earlier, id: "2" }, { status: 201 })
      : Response.json(earlier);
  const router = open("/rehearsals/new?from=1");
  expect((await screen.findByLabelText<HTMLInputElement>("Name")).value).toBe("earlier");
  expect(screen.getByRole("radio", { name: "1,234" }).getAttribute("aria-checked")).toBe("true");

  fireEvent.click(screen.getByRole("button", { name: "Start rehearsal" }));
  expect(await screen.findByText("The rehearsal")).toBeTruthy();
  expect(router.state.location.pathname).toBe("/rehearsals/2");
  const sent = requests.find((r) => r.method === "POST" && r.url.endsWith("/rehearsals"))!;
  expect(await sent.json()).toEqual({
    name: "earlier",
    schemaSql: earlier.schemaSql,
    migrationSql: earlier.migrationSql,
    settings: earlier.settings,
  });
});

test("shows what the API says is wrong, until the form changes", async () => {
  answer = (request) =>
    request.method === "POST"
      ? Response.json(
          { code: "invalid_rehearsal", detail: "Give the rehearsal a name.", status: 400 },
          { status: 400 },
        )
      : Response.json({ items: [] });
  open("/rehearsals/new");
  fireEvent.click(await screen.findByRole("button", { name: "Start rehearsal" }));
  expect(await screen.findByText("Give the rehearsal a name.")).toBeTruthy();
  fireEvent.input(screen.getByLabelText("Name"), { target: { value: "n" } });
  await waitFor(() => expect(screen.queryByText("Give the rehearsal a name.")).toBeNull());
});

test("shows the progress of a file, and then fills in the form", async () => {
  answer = list({ items: [] });
  open("/rehearsals/new");
  await screen.findByRole("button", { name: "Start rehearsal" });
  const [migration] = document.querySelectorAll<HTMLInputElement>("input[type=file]");
  const file = new File(["DROP TABLE a;"], "drop_a.sql");
  fireEvent.change(migration!, { target: { files: [file] } });
  expect(screen.getByRole("status", { name: "Loading drop_a.sql" })).toBeTruthy();
  expect(screen.getByLabelText<HTMLInputElement>("Name").value).toBe("");

  await waitFor(
    () => expect(screen.getByLabelText<HTMLInputElement>("Name").value).toBe("drop_a"),
    { timeout: 4_000 },
  );
  expect(screen.getByLabelText<HTMLTextAreaElement>("Edit drop_a.sql").value).toBe("DROP TABLE a;");
  expect(screen.queryByRole("status", { name: "Loading drop_a.sql" })).toBeNull();
});

test("gives hints while somebody writes", async () => {
  answer = (request) =>
    Response.json(
      request.url.endsWith("/hints")
        ? {
            hints: [
              { line: 1, text: "CREATE INDEX stops writes to orders.", mistake: false },
              { line: 3, text: "Syntax error.", mistake: true },
            ],
          }
        : { items: [] },
    );
  open("/rehearsals/new");
  const editor = await screen.findByLabelText("Edit migration.sql");
  expect(requests.some((r) => r.url.endsWith("/hints"))).toBe(false); // nothing to say yet
  fireEvent.change(editor, { target: { value: "CREATE INDEX a ON orders (b)" } });
  expect(await screen.findByText("One thing to look at")).toBeTruthy();
  expect(screen.getByText("CREATE INDEX stops writes to orders.")).toBeTruthy();
  expect(screen.getByText("This does not work yet")).toBeTruthy();
  const sent = requests.find((r) => r.url.endsWith("/hints"))!;
  expect(await sent.json()).toEqual({
    migrationSql: "CREATE INDEX a ON orders (b)",
    oneTransaction: false,
  });
  fireEvent.change(editor, { target: { value: "" } });
  expect(screen.queryByText("One thing to look at")).toBeNull();
});

test("takes the schema and the settings from the project", async () => {
  const { settings } = earlier;
  const schema = { number: 3, tables: 42, size: 10, createdAt: "2026-12-26T10:00:00Z" };
  answer = (request) => {
    if (request.url.endsWith("/projects"))
      return Response.json({
        items: [
          { id: "p1", name: "storefront", settings, schema, rehearsals: 0, createdAt: "" },
          { id: "p2", name: "billing", settings, schema, rehearsals: 0, createdAt: "" },
        ],
      });
    if (request.url.endsWith("/hints")) return Response.json({ hints: [] });
    return Response.json({ ...earlier, id: "2" }, { status: 201 });
  };
  const router = open("/rehearsals/new?project=p2");
  expect(await screen.findByText("billing, version 3")).toBeTruthy();
  fireEvent.change(screen.getByLabelText("Edit migration.sql"), { target: { value: "SELECT 1" } });
  fireEvent.change(screen.getByLabelText("Name"), { target: { value: "n" } });
  fireEvent.click(screen.getByRole("button", { name: "Start rehearsal" }));
  await waitFor(() => expect(router.state.location.pathname).toBe("/rehearsals/2"));
  const sent = requests.find((r) => r.method === "POST" && r.url.endsWith("/rehearsals"))!;
  expect(await sent.json()).toEqual({
    name: "n",
    migrationSql: "SELECT 1",
    projectId: "p2",
    settings,
  });
});
