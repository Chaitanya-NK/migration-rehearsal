import { type ReactNode, useEffect, useState } from "react";
import { LoadingOverlay, Spinner } from "@rehearsal/ui";
import { useIsFetching } from "@tanstack/react-query";
import { useLocation } from "react-router";

// A spinner that comes and goes in a blink looks like a fault.
const minimumMs = 400;
// One answer can lead to the next question, so wait a moment for that.
const settleMs = 60;

/** Shows a spinner until a new page has all its data, and then lets the page appear. */
export function PageTransition({ children }: { children: ReactNode }) {
  // Only the path counts. A filter changes the rest of the address, and stays instant.
  const { pathname } = useLocation();
  // Requests that a page still waits for. Refreshing data that is there does not count.
  const waiting = useIsFetching({ predicate: (query) => query.state.data === undefined }) > 0;
  const [seen, setSeen] = useState(""); // the path whose spinner was visible long enough
  const [ready, setReady] = useState(""); // the path that is on the screen
  const loading = ready !== pathname;

  useEffect(() => {
    if (!loading) return;
    const timer = setTimeout(() => setSeen(pathname), minimumMs);
    return () => clearTimeout(timer);
  }, [loading, pathname]);

  useEffect(() => {
    if (!loading || waiting || seen !== pathname) return;
    const timer = setTimeout(() => setReady(pathname), settleMs);
    return () => clearTimeout(timer);
  }, [loading, waiting, seen, pathname]);

  return (
    <LoadingOverlay
      visible={loading}
      blur={false}
      loader={
        // In the middle of the window, because a page can be much taller than that.
        <div className="fixed top-1/2 left-1/2 -translate-1/2 md:left-[calc(50%+8rem)]">
          <Spinner size="lg" label="Loading page" />
        </div>
      }
    >
      {/* The new page is already here, so that it can ask for its data, but nobody sees it. */}
      <div
        className={
          loading
            ? "translate-y-2 opacity-0"
            : "translate-none opacity-100 transition-[opacity,translate] duration-300 ease-out"
        }
      >
        {children}
      </div>
    </LoadingOverlay>
  );
}
