import type { ApiToken } from "@rehearsal/api-client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { TokensPage } from ".";

const token: ApiToken = {
  id: "t1",
  name: "CI pipeline",
  hint: "4F2A",
  canRun: true,
  user: "Asha Rao",
  createdAt: "2026-12-20T10:00:00Z",
  expiresAt: "2020-01-01T10:00:00Z",
};
let tokens: ApiToken[];
let requests: { method: string; path: string; body?: unknown }[];

beforeEach(() => {
  requests = [];
  tokens = [token];
  vi.stubGlobal("fetch", async (request: Request) => {
    const path = new URL(request.url).pathname.replace("/api/v1", "");
    const text = await request.text();
    requests.push({ method: request.method, path, body: text ? JSON.parse(text) : undefined });
    if (path === "/me") return Response.json({ role: "member" });
    if (request.method === "POST") {
      tokens = [token];
      return Response.json({ secret: "rhl_SECRET", token }, { status: 201 });
    }
    if (request.method === "DELETE") return new Response(null, { status: 204 });
    return Response.json({ items: tokens });
  });
});
afterEach(cleanup);

const open = () =>
  render(
    <QueryClientProvider client={new QueryClient()}>
      <TokensPage />
    </QueryClientProvider>,
  );

test("shows the secret of the first token once", async () => {
  tokens = [];
  open();
  await screen.findByText("No tokens yet");
  fireEvent.click(await screen.findByRole("button", { name: "Create token" }));
  const dialog = await screen.findByRole("dialog");
  const submit = within(dialog).getByRole("button", { name: "Create token" });
  expect(submit.hasAttribute("disabled")).toBe(true);
  fireEvent.change(within(dialog).getByLabelText("Name"), { target: { value: "laptop" } });
  fireEvent.click(submit);
  expect((await screen.findByLabelText<HTMLInputElement>("Token")).value).toBe("rhl_SECRET");
  // The list is not empty any more, and the secret must still be there.
  expect(await screen.findByText("CI pipeline")).toBeTruthy();
  expect(screen.getByDisplayValue("rhl_SECRET")).toBeTruthy();
  expect(requests.find((r) => r.method === "POST")!.body).toEqual({
    name: "laptop",
    canRun: true,
    days: 90,
  });
  fireEvent.click(screen.getByRole("button", { name: "Done" }));
  await waitFor(() => expect(screen.queryByDisplayValue("rhl_SECRET")).toBeNull());
});

test("asks before it revokes a token", async () => {
  open();
  expect(await screen.findByText("Expired")).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Revoke CI pipeline" }));
  const dialog = await screen.findByRole("dialog");
  expect(requests.some((r) => r.method === "DELETE")).toBe(false);
  fireEvent.click(within(dialog).getByRole("button", { name: "Revoke" }));
  await waitFor(() =>
    expect(requests.some((r) => r.method === "DELETE" && r.path === "/tokens/t1")).toBe(true),
  );
});
