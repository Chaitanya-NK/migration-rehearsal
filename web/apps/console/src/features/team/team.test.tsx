import type { Team } from "@rehearsal/api-client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { TeamPage } from ".";

const joinedAt = "2026-12-20T10:00:00Z";
const team: Team = {
  members: [
    {
      user: { id: "1", name: "Asha Rao", login: "asha" },
      role: "owner",
      rehearsals: 31,
      joinedAt,
      activeAt: joinedAt,
    },
    {
      user: { id: "2", name: "Tom Becker", login: "tom" },
      role: "member",
      rehearsals: 0,
      joinedAt,
    },
  ],
  invitations: [
    { id: "i1", role: "viewer", login: "mei", createdAt: joinedAt, expiresAt: joinedAt },
  ],
};
let role: string;
let requests: { method: string; path: string; body?: unknown }[];

beforeEach(() => {
  role = "owner";
  requests = [];
  vi.stubGlobal("fetch", async (request: Request) => {
    const path = new URL(request.url).pathname.replace("/api/v1", "");
    const text = await request.text();
    requests.push({ method: request.method, path, body: text ? JSON.parse(text) : undefined });
    if (path === "/me") {
      const organization = { id: "o", name: "Northwind" };
      return Response.json({
        user: team.members[0]!.user,
        organization,
        role,
        teams: [organization],
      });
    }
    if (path === "/me/notifications")
      return Response.json({ available: true, dangerous: true, mine: false, failed: false });
    if (request.method === "POST")
      return Response.json(
        { url: "https://r.example/invite/SECRET", invitation: team.invitations[0] },
        { status: 201 },
      );
    if (request.method === "PATCH")
      return Response.json(
        { code: "last_owner", detail: "A team needs an owner." },
        { status: 409 },
      );
    if (request.method === "DELETE") return new Response(null, { status: 204 });
    return Response.json(role === "owner" ? team : { ...team, invitations: [] });
  });
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <TeamPage />
    </QueryClientProvider>,
  );
});
afterEach(cleanup);

test("creates a link, and shows it once", async () => {
  fireEvent.click(await screen.findByRole("button", { name: "Invite somebody" }));
  const dialog = await screen.findByRole("dialog");
  fireEvent.change(within(dialog).getByLabelText("GitHub username"), { target: { value: "mei" } });
  fireEvent.change(await within(dialog).findByLabelText("Email address"), {
    target: { value: "mei@example.com" },
  });
  fireEvent.click(within(dialog).getByRole("button", { name: "Send invitation" }));
  const link = await screen.findByLabelText<HTMLInputElement>("Invitation link");
  expect(link.value).toBe("https://r.example/invite/SECRET");
  expect(requests.find((r) => r.method === "POST")).toEqual({
    method: "POST",
    path: "/team/invitations",
    body: { role: "member", login: "mei", email: "mei@example.com" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Done" }));
  fireEvent.click(screen.getByRole("button", { name: "Invite somebody" }));
  await screen.findByRole("button", { name: "Create link" });
  expect(screen.queryByLabelText("Invitation link")).toBeNull();
});

test("asks before it removes somebody, and revokes a link", async () => {
  fireEvent.click(await screen.findByRole("button", { name: "Remove Tom Becker" }));
  expect(requests.some((r) => r.method === "DELETE")).toBe(false);
  fireEvent.click(
    within(await screen.findByRole("dialog")).getByRole("button", { name: "Remove" }),
  );
  await waitFor(() =>
    expect(requests.some((r) => r.method === "DELETE" && r.path === "/team/members/2")).toBe(true),
  );
  fireEvent.click(await screen.findByRole("button", { name: "Revoke the invitation for mei" }));
  await waitFor(() =>
    expect(requests.some((r) => r.method === "DELETE" && r.path === "/team/invitations/i1")).toBe(
      true,
    ),
  );
});

test("lets others only look, and leave", async () => {
  cleanup();
  role = "viewer";
  render(
    <QueryClientProvider client={new QueryClient()}>
      <TeamPage />
    </QueryClientProvider>,
  );
  expect(await screen.findByText("2 people in Northwind")).toBeTruthy();
  expect(await screen.findByRole("button", { name: "Leave the team" })).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Invite somebody" })).toBeNull();
  expect(screen.queryByRole("button", { name: /Remove/ })).toBeNull();
  expect(screen.queryByRole("combobox")).toBeNull();
});
