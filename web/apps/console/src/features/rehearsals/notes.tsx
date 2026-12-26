import type { SaferVersion } from "@rehearsal/api-client";

/** Remarks about the original, each with its line. */
export function Notes({ notes }: { notes: SaferVersion["changes"] }) {
  return (
    <ul className="flex flex-col gap-3">
      {notes.map((note, i) => (
        <li key={i} className="flex flex-col gap-0.5 sm:flex-row sm:gap-4">
          <span className="shrink-0 font-mono text-xs leading-6 text-subtle sm:w-14">
            {note.line > 0 ? `Line ${note.line}` : "Overall"}
          </span>
          <span>{note.text}</span>
        </li>
      ))}
    </ul>
  );
}
