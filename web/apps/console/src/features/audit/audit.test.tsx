import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { AuditPage } from ".";

afterEach(cleanup);

test("shows the log, older pages and a search", async () => {
  const event = { id: "2", at: "2026-12-25T15:33:00Z", person: "Asha Rao", target: "storefront" };
  vi.stubGlobal("fetch", (request: Request) => {
    const { searchParams } = new URL(request.url);
    if (searchParams.get("search")) return Promise.resolve(Response.json({ items: [] }));
    return Promise.resolve(
      Response.json(
        searchParams.get("before") === "2"
          ? { items: [{ ...event, id: "1", action: "Created a project" }] }
          : { items: [{ ...event, action: "Uploaded a schema", token: "CI pipeline" }], next: "2" },
      ),
    );
  });
  render(
    <QueryClientProvider client={new QueryClient()}>
      <AuditPage />
    </QueryClientProvider>,
  );
  expect(await screen.findByText("Uploaded a schema")).toBeTruthy();
  expect(screen.getByText("with the token CI pipeline")).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Show older ones" }));
  expect(await screen.findByText("Created a project")).toBeTruthy();
  fireEvent.change(screen.getByLabelText("Search events"), { target: { value: "nobody" } });
  expect(await screen.findByText("Nothing matches")).toBeTruthy();
});
