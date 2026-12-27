import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { SettingsPage } from ".";

let role: string;
let requests: { method: string; path: string; body?: unknown }[];

beforeEach(() => {
  role = "owner";
  requests = [];
  let settings = { name: "Northwind", keepMonths: 12 };
  vi.stubGlobal("fetch", async (request: Request) => {
    const path = new URL(request.url).pathname.replace("/api/v1", "");
    const text = await request.text();
    const body = text ? (JSON.parse(text) as Partial<typeof settings>) : undefined;
    requests.push({ method: request.method, path, body });
    if (path === "/me") return Response.json({ role });
    if (request.method === "DELETE")
      return Response.json({ code: "wrong_name", detail: "Not this one." }, { status: 400 });
    settings = { ...settings, ...body };
    return Response.json(settings);
  });
});
afterEach(cleanup);

const open = () =>
  render(
    <QueryClientProvider client={new QueryClient()}>
      <SettingsPage />
    </QueryClientProvider>,
  );

test("renames the team", async () => {
  open();
  const name = await screen.findByLabelText("Name");
  expect(await screen.findByRole("button", { name: "Saved" })).toBeTruthy();
  fireEvent.change(name, { target: { value: "Southwind" } });
  fireEvent.click(screen.getByRole("button", { name: "Save changes" }));
  expect(await screen.findByText("For everybody in Southwind")).toBeTruthy();
  expect(requests.find((r) => r.method === "PATCH")!.body).toEqual({
    name: "Southwind",
    keepMonths: 12,
  });
});

test("deletes the team only after somebody has typed its name", async () => {
  open();
  fireEvent.click(await screen.findByRole("button", { name: "Delete team" }));
  const dialog = within(await screen.findByRole("dialog"));
  const go = dialog.getByRole("button", { name: "Delete team" });
  fireEvent.change(dialog.getByLabelText(/^Type/), { target: { value: "northwind" } });
  expect(go.hasAttribute("disabled")).toBe(true);
  fireEvent.change(dialog.getByLabelText(/^Type/), { target: { value: "Northwind" } });
  fireEvent.click(go);
  expect(await dialog.findByText("Not this one.")).toBeTruthy();
  await waitFor(() =>
    expect(requests.find((r) => r.method === "DELETE")).toEqual({
      method: "DELETE",
      path: "/team",
      body: { name: "Northwind" },
    }),
  );
});

test("shows others the settings, without a way to change them", async () => {
  role = "member";
  open();
  expect(await screen.findByText("Only an owner can change these.")).toBeTruthy();
  expect(screen.queryByRole("button", { name: /Save|Delete/ })).toBeNull();
});
