import { type ReactNode, useState } from "react";
import {
  Alert,
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@rehearsal/ui";
import { useMutation } from "@tanstack/react-query";

type AskProps = {
  action: string;
  label: string;
  title: string;
  run: () => Promise<void>;
  done: () => unknown;
  children: ReactNode;
};

/** A button that asks before it does something that nobody can undo. */
export function Ask({ action, label, title, run, done, children }: AskProps) {
  const [asking, setAsking] = useState(false);
  const act = useMutation({
    mutationFn: run,
    onSuccess: async () => {
      setAsking(false);
      await done();
    },
  });
  return (
    <>
      <Button
        variant="outline"
        size="sm"
        aria-label={label}
        onClick={() => {
          act.reset();
          setAsking(true);
        }}
      >
        {action}
      </Button>
      <Dialog open={asking} onOpenChange={setAsking}>
        <DialogContent size="md" className="text-left">
          <DialogHeader>
            <DialogTitle>{title}</DialogTitle>
            <DialogDescription>{children}</DialogDescription>
          </DialogHeader>
          {act.error ? (
            <Alert tone="danger" title="That did not work">
              {act.error.message}
            </Alert>
          ) : null}
          <DialogFooter>
            <Button variant="outline" onClick={() => setAsking(false)}>
              Cancel
            </Button>
            <Button variant="destructive" disabled={act.isPending} onClick={() => act.mutate()}>
              {action}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
}
