import type { ReactNode } from "react";
import { ThemeProvider } from "@kineticui/core/theme";

/** Puts Kinetic UI's Ocean theme on the whole page. */
export function OceanTheme({ children }: { children: ReactNode }) {
  return (
    <ThemeProvider defaultMode="light" defaultTheme="ocean" storageKey={null}>
      {children}
    </ThemeProvider>
  );
}
