import { RewindIcon } from "@rehearsal/ui";

export function Brand() {
  return (
    <div className="flex items-center gap-2.5 px-1.5 py-1">
      <span className="flex size-8 items-center justify-center rounded-lg bg-accent text-accent-foreground">
        <RewindIcon size={16} />
      </span>
      <span className="font-display font-semibold">Rehearsal</span>
    </div>
  );
}
