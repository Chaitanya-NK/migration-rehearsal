import { useState } from "react";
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
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { api } from "@/lib/api";

/** Asks first, and then stops the rehearsal. */
export function CancelButton({ id }: { id: string }) {
  const [asking, setAsking] = useState(false);
  const queryClient = useQueryClient();
  const cancel = useMutation({
    mutationFn: () => api.cancelRehearsal(id),
    onSuccess: (cancelled) => {
      setAsking(false);
      queryClient.setQueryData(["rehearsal", id], cancelled);
      void queryClient.invalidateQueries({ queryKey: ["rehearsals"] });
    },
  });

  return (
    <>
      <Button variant="destructive" onClick={() => setAsking(true)}>
        Cancel run
      </Button>
      <Dialog open={asking} onOpenChange={setAsking}>
        <DialogContent size="md">
          <DialogHeader>
            <DialogTitle>Cancel this rehearsal?</DialogTitle>
            <DialogDescription>
              The throwaway database is destroyed and no verdict is saved. You can start again with
              the same migration.
            </DialogDescription>
          </DialogHeader>
          {cancel.error ? (
            <Alert tone="danger" title="It could not be cancelled">
              {cancel.error.message}
            </Alert>
          ) : null}
          <DialogFooter>
            <Button variant="outline" onClick={() => setAsking(false)}>
              Keep running
            </Button>
            <Button
              variant="destructive"
              disabled={cancel.isPending}
              onClick={() => cancel.mutate()}
            >
              {cancel.isPending ? "Cancelling…" : "Cancel run"}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
}
