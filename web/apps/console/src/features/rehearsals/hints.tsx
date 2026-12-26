import { useEffect, useState } from "react";
import type { Hint } from "@rehearsal/api-client";
import { Alert } from "@rehearsal/ui";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { api } from "@/lib/api";

type HintsProps = { migration: string; oneTransaction: boolean };

/** Remarks about a migration, a moment after somebody stops typing. */
export function Hints({ migration, oneTransaction }: HintsProps) {
  const [settled, setSettled] = useState(migration);
  useEffect(() => {
    const timer = setTimeout(() => setSettled(migration), 400);
    return () => clearTimeout(timer);
  }, [migration]);

  const { data: hints = [] } = useQuery({
    queryKey: ["hints", settled, oneTransaction],
    queryFn: ({ signal }) => api.hints(settled, oneTransaction, signal),
    enabled: settled.trim() !== "",
    placeholderData: keepPreviousData, // so that nothing jumps while we ask
    staleTime: Infinity,
    gcTime: 60_000,
    retry: false, // hints are nice to have
  });
  if (migration.trim() === "") return null;

  const mistakes = hints.filter((h) => h.mistake);
  const warnings = hints.filter((h) => !h.mistake);
  return (
    <div aria-live="polite" className="flex flex-col gap-4 empty:hidden">
      {mistakes.length > 0 ? (
        <Alert tone="danger" title="This does not work yet">
          <Lines hints={mistakes} />
        </Alert>
      ) : null}
      {warnings.length > 0 ? (
        <Alert
          tone="warning"
          title={
            warnings.length === 1 ? "One thing to look at" : `${warnings.length} things to look at`
          }
        >
          <Lines hints={warnings} />
          <p className="mt-2">The rehearsal measures what they really do.</p>
        </Alert>
      ) : null}
    </div>
  );
}

const atMost = 6;

function Lines({ hints }: { hints: Hint[] }) {
  return (
    <ul className="flex flex-col gap-1">
      {hints.slice(0, atMost).map((hint, i) => (
        <li key={i} className="flex gap-3">
          <span className="shrink-0 font-mono text-xs leading-[inherit]">Line {hint.line}</span>
          <span>{hint.text}</span>
        </li>
      ))}
      {hints.length > atMost ? <li>And {hints.length - atMost} more.</li> : null}
    </ul>
  );
}
