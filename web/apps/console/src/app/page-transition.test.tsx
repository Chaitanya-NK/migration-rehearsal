import { QueryClient, QueryClientProvider, useQuery } from "@tanstack/react-query";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { createMemoryRouter, Link, Outlet, RouterProvider } from "react-router";
import { afterEach, expect, test } from "vitest";
import { PageTransition } from "./page-transition";

afterEach(cleanup);

test("hides a new page until its data is there, but not for a new filter", async () => {
  let answer: (data: string) => void = () => {};
  function Slow() {
    const { data } = useQuery({
      queryKey: ["slow"],
      queryFn: () => new Promise<string>((done) => (answer = done)),
    });
    return <p>{data ?? "Nothing yet"}</p>;
  }
  const router = createMemoryRouter([
    {
      element: (
        <>
          <Link to="/slow">Go</Link>
          <Link to="/slow?verdict=safe">Filter</Link>
          <PageTransition>
            <Outlet />
          </PageTransition>
        </>
      ),
      children: [
        { index: true, element: <p>First</p> },
        { path: "slow", element: <Slow /> },
      ],
    },
  ]);
  render(
    <QueryClientProvider client={new QueryClient()}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  const spinner = () => screen.queryByLabelText("Loading page");
  await waitFor(() => expect(spinner()).toBeNull());

  fireEvent.click(screen.getByText("Go"));
  await waitFor(() => expect(spinner()).toBeTruthy());
  await act(() => new Promise((done) => setTimeout(done, 700))); // longer than the minimum
  expect(spinner()).toBeTruthy();
  expect(screen.getByText("Nothing yet").parentElement!.className).toContain("opacity-0");

  act(() => answer("The data"));
  await waitFor(() => expect(spinner()).toBeNull());
  expect(screen.getByText("The data").parentElement!.className).toContain("opacity-100");

  fireEvent.click(screen.getByText("Filter"));
  await waitFor(() => expect(router.state.location.search).toBe("?verdict=safe"));
  expect(spinner()).toBeNull();
});
