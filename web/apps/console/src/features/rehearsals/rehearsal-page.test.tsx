import type { Rehearsal, RehearsalEvent } from "@rehearsal/api-client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { RehearsalPage } from "./rehearsal-page";

const running: Rehearsal = {
  id: "1",
  name: "add_paid_column",
  status: "running",
  longestWaitMs: 0,
  createdAt: "2026-12-26T10:00:00Z",
  startedAt: "2026-12-26T10:00:01Z",
  schemaSql: "",
  migrationSql: "",
  settings: { postgresVersion: 17, rows: 1000, trafficRate: 200, oneTransaction: false },
};

/** Stands in for the browser's EventSource, which jsdom does not have. */
class FakeEventSource extends EventTarget {
  static readonly CLOSED = 2;
  static latest: FakeEventSource;
  readyState = 1;
  onopen?: () => void;
  onmessage?: (message: { data: string }) => void;
  onerror?: () => void;
  constructor(readonly url: string) {
    super();
    FakeEventSource.latest = this;
  }
  close() {
    this.readyState = 2;
  }
  send(event: Partial<RehearsalEvent>) {
    const full = { id: 1, at: "2026-12-26T10:00:02Z", text: "", ...event };
    act(() => this.onmessage?.({ data: JSON.stringify(full) }));
  }
}

let rehearsal: Rehearsal;
beforeEach(() => {
  rehearsal = running;
  vi.stubGlobal("EventSource", FakeEventSource);
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      disconnect() {}
    },
  );
  vi.stubGlobal("fetch", (request: Request) => {
    if (request.url.endsWith("/cancel")) rehearsal = { ...running, status: "cancelled" };
    if (request.url.endsWith("/report"))
      return Promise.resolve(
        Response.json({
          verdict: "safe",
          findings: [],
          statements: [],
          requests: [],
          tables: [],
        }),
      );
    return Promise.resolve(Response.json(rehearsal));
  });
  const router = createMemoryRouter([{ path: "/rehearsals/:id", element: <RehearsalPage /> }], {
    initialEntries: ["/rehearsals/1"],
  });
  render(
    <QueryClientProvider client={new QueryClient()}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
});
afterEach(cleanup);

test("follows a rehearsal, and keeps the run when it is over", async () => {
  expect(await screen.findByText("Running")).toBeTruthy();
  const source = FakeEventSource.latest;
  expect(source.url).toMatch(/\/api\/v1\/rehearsals\/1\/events$/);

  source.send({ stage: "sandbox", text: "Starting PostgreSQL 17 in a sandbox." });
  source.send({
    stage: "migration",
    traffic: {
      answered: 150,
      failed: 0,
      slowestMs: 4,
      stuck: [{ kind: "write", table: "orders", requests: 41, longestMs: 1_900 }],
    },
  });
  expect(screen.getByText("Migrating")).toBeTruthy();
  expect(screen.getByText("41 writes and 0 reads")).toBeTruthy();
  expect(screen.getByRole("log").textContent).toContain("41 writes waiting on orders");

  act(() => source.onerror?.());
  expect(screen.getByText("The connection was lost")).toBeTruthy();
  act(() => source.onopen?.());
  expect(screen.queryByText("The connection was lost")).toBeNull();

  // The run stays when it is over, and the report is one click away.
  rehearsal = { ...running, status: "finished", verdict: "safe" };
  act(() => void source.dispatchEvent(new Event("end")));
  expect(await screen.findByText("This migration is safe")).toBeTruthy();
  expect(source.readyState).toBe(FakeEventSource.CLOSED);
  expect(screen.getByRole("log").textContent).toContain("41 writes waiting on orders");

  // Choosing a stage leaves only its lines in the log.
  fireEvent.click(screen.getByRole("button", { name: /^Start PostgreSQL/ }));
  expect(screen.getByText("Version")).toBeTruthy();
  expect(screen.getByRole("log").textContent).not.toContain("41 writes");
  fireEvent.click(screen.getByRole("button", { name: "Show the whole run" }));
  expect(screen.getByRole("log").textContent).toContain("41 writes");

  fireEvent.click(screen.getByRole("button", { name: "See the report" }));
  expect(await screen.findByText("Nothing got in the way of the traffic.")).toBeTruthy();
});

test("asks before it cancels", async () => {
  fireEvent.click(await screen.findByRole("button", { name: "Cancel run" }));
  const dialog = await screen.findByRole("dialog");
  fireEvent.click(within(dialog).getByRole("button", { name: "Cancel run" }));
  expect(await screen.findByText("This rehearsal was cancelled")).toBeTruthy();
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
});
