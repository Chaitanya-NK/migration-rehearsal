import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { OceanTheme } from "@rehearsal/ui";
import { RouterProvider } from "react-router";
import { router } from "./router";

const queryClient = new QueryClient({ defaultOptions: { queries: { retry: 1 } } });

export function App() {
  return (
    <OceanTheme>
      <QueryClientProvider client={queryClient}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </OceanTheme>
  );
}
