import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { SamplePage } from "./sample-page";

const ask = vi.fn(() => Promise.reject(new Error("The sample must not need a server.")));

beforeEach(() => {
  ask.mockClear();
  vi.stubGlobal("fetch", ask);
  vi.stubGlobal("matchMedia", () => ({ matches: true }));
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      disconnect() {}
    },
  );
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const open = (address: string) =>
  render(
    <RouterProvider
      router={createMemoryRouter([{ path: "sample/:version?", element: <SamplePage /> }], {
        initialEntries: [address],
      })}
    />,
  );

test("shows the report, the run and the comparison without a server", async () => {
  open("/sample");
  await screen.findByText(/^Reads and writes on orders had to wait/);
  expect(screen.queryByText("Run again")).toBeNull();

  fireEvent.click(screen.getByRole("radio", { name: "Run" }));
  await screen.findByText(/Somebody starts a slow query/);
  fireEvent.click(screen.getByRole("radio", { name: "Compare" }));
  await screen.findByText("Copy the safer SQL");
  const links = screen.getAllByText("Open the report").map((l) => l.getAttribute("href"));
  expect(links).toEqual(["/sample?view=report", "/sample/safer"]);
  expect(ask).not.toHaveBeenCalled();
});

test("shows the safer version", async () => {
  open("/sample/safer");
  const back = await screen.findByText("Compare with the original");
  expect(back.getAttribute("href")).toBe("/sample?view=compare");
  expect(ask).not.toHaveBeenCalled();
});
