import type { SystemStatus } from "@rehearsal/api-client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { SystemPage } from "./system-page";

afterEach(cleanup);

const healthy: SystemStatus = {
  state: "up",
  version: "v0.1.0",
  checkedAt: "2026-12-25T15:30:00Z",
  components: [
    { name: "api", state: "up", detail: "Answering requests." },
    { name: "database", state: "up", detail: "Accepting queries." },
    {
      name: "worker",
      state: "up",
      detail: "Ready to run rehearsals.",
      lastSeenAt: "2026-12-25T15:29:58Z",
    },
  ],
};

function renderWith(respond: () => Promise<Response>) {
  vi.stubGlobal("fetch", vi.fn(respond));
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <SystemPage />
    </QueryClientProvider>,
  );
}

test("shows every component when all is well", async () => {
  renderWith(() => Promise.resolve(Response.json(healthy)));
  expect(await screen.findByText("Everything is working")).toBeTruthy();
  expect(within(screen.getByRole("list")).getAllByText("Working")).toHaveLength(3);
});

test("says which part is down", async () => {
  const [apiPart, databasePart] = healthy.components;
  const status: SystemStatus = {
    ...healthy,
    state: "degraded",
    components: [
      apiPart!,
      databasePart!,
      { name: "worker", state: "down", detail: "Last reported 40s ago." },
    ],
  };
  renderWith(() => Promise.resolve(Response.json(status)));
  expect(await screen.findByText("Part of the service needs attention")).toBeTruthy();
  expect(screen.getByText("Last reported 40s ago.")).toBeTruthy();
});

test("explains that the API cannot be reached", async () => {
  renderWith(() => Promise.reject(new TypeError("Failed to fetch")));
  expect(await screen.findByText("The API is not answering")).toBeTruthy();
});

test("covers the results while a manual check runs", async () => {
  renderWith(() => Promise.resolve(Response.json(healthy)));
  const button = screen.getByRole<HTMLButtonElement>("button", { name: "Check now" });
  await screen.findByText("Everything is working");
  expect(screen.queryByLabelText("Checking")).toBeNull();

  fireEvent.click(button);
  expect(screen.getByLabelText("Checking")).toBeTruthy();
  expect(button.disabled).toBe(true);

  await waitFor(() => expect(button.disabled).toBe(false), { timeout: 2_000 });
  expect(screen.queryByLabelText("Checking")).toBeNull();
  expect(fetch).toHaveBeenCalledTimes(2);
});

test("names the build of a release", async () => {
  renderWith(() =>
    Promise.resolve(Response.json({ ...healthy, build: "7", commit: "0123456789abcdef" })),
  );
  expect(await screen.findByText(/Version v0\.1\.0 \(build 7, commit 0123456\)/)).toBeTruthy();
});
