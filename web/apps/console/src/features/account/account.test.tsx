import { QueryClientProvider, useQuery } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { createQueryClient } from "@/lib/query-client";
import { api } from "@/lib/api";
import { AccountCard, RequireAccount, SignInPage } from ".";

const me = {
  user: { id: "1", name: "Asha Rao", login: "asha" },
  organization: { id: "2", name: "Northwind" },
  role: "owner",
};

let signedIn: boolean;
let ways: { github: boolean; local: boolean };
beforeEach(() => {
  signedIn = false;
  ways = { github: true, local: true };
  vi.stubGlobal("fetch", (request: Request) => {
    const { pathname } = new URL(request.url);
    if (pathname === "/api/v1/auth") return Promise.resolve(Response.json(ways));
    if (pathname === "/api/v1/auth/local") signedIn = true;
    if (pathname === "/api/v1/auth/sign-out") signedIn = false;
    if (pathname.startsWith("/api/v1/auth/"))
      return Promise.resolve(new Response(null, { status: 204 }));
    if (!signedIn)
      return Promise.resolve(
        Response.json({ code: "signed_out", detail: "Sign in first." }, { status: 401 }),
      );
    return Promise.resolve(Response.json(pathname === "/api/v1/me" ? me : { items: [] }));
  });
});
afterEach(cleanup);

function Work() {
  const { refetch } = useQuery({ queryKey: ["list"], queryFn: () => api.listRehearsals({}) });
  return <button onClick={() => void refetch()}>Work</button>;
}

function open(address: string) {
  const router = createMemoryRouter(
    [
      { path: "/sign-in", element: <SignInPage /> },
      {
        path: "*",
        element: (
          <RequireAccount>
            <Work />
            <AccountCard />
          </RequireAccount>
        ),
      },
    ],
    { initialEntries: [address] },
  );
  render(
    <QueryClientProvider client={createQueryClient()}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return router;
}
const where = (router: ReturnType<typeof open>) =>
  router.state.location.pathname + router.state.location.search;

test("asks people to sign in, brings them back, and lets them out", async () => {
  const router = open("/rehearsals/1?view=run");
  const github = await screen.findByRole("link", { name: "Continue with GitHub" });
  const next = encodeURIComponent("/rehearsals/1?view=run");
  expect(github.getAttribute("href")).toBe(`/api/v1/auth/github?next=${next}`);

  fireEvent.click(screen.getByRole("button", { name: "Continue as local developer" }));
  expect(await screen.findByText("Asha Rao")).toBeTruthy();
  expect(screen.getByText("Northwind")).toBeTruthy();
  expect(where(router)).toBe("/rehearsals/1?view=run");

  fireEvent.click(screen.getByRole("button", { name: "Sign out" }));
  expect(await screen.findByText("Sign in to Rehearsal")).toBeTruthy();
  expect(where(router)).toBe("/sign-in");
});

test("notices when the session has ended", async () => {
  signedIn = true;
  const router = open("/system");
  const work = await screen.findByRole("button", { name: "Work" });
  signedIn = false;
  fireEvent.click(work);
  expect(await screen.findByText("Sign in to Rehearsal")).toBeTruthy();
  expect(where(router)).toBe("/sign-in?next=%2Fsystem");
  await waitFor(() => expect(where(router)).toBe("/sign-in?next=%2Fsystem")); // and it stays there
});

test("explains problems, and offers only what works", async () => {
  ways = { github: true, local: false };
  open("/sign-in?problem=not_invited");
  expect(await screen.findByText(/has no access yet/)).toBeTruthy();
  expect(await screen.findByRole("link", { name: "Continue with GitHub" })).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Continue as local developer" })).toBeNull();
});

test("never leads to another website", async () => {
  signedIn = true;
  const router = open(`/sign-in?next=${encodeURIComponent("//evil.example")}`);
  expect(await screen.findByText("Asha Rao")).toBeTruthy();
  expect(where(router)).toBe("/");
});
