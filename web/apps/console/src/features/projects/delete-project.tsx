import { useState } from "react";
import type { Project } from "@rehearsal/api-client";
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
import { useNavigate } from "react-router";
import { api } from "@/lib/api";
import { Card } from "@/lib/card";

/** Asks first, because nobody can undo it. */
export function DeleteProject({ project: { id, name } }: { project: Project }) {
  const [asking, setAsking] = useState(false);
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const remove = useMutation({
    mutationFn: () => api.deleteProject(id),
    onSuccess: async () => {
      await navigate("/projects");
      queryClient.removeQueries({ queryKey: ["project", id] });
      void queryClient.invalidateQueries({ queryKey: ["projects"] });
      void queryClient.invalidateQueries({ queryKey: ["rehearsals"] });
    },
  });
  return (
    <Card
      title="Delete this project"
      description="Its schemas and settings go away. Its rehearsals and reports stay."
      aside={
        <Button variant="destructive" size="sm" onClick={() => setAsking(true)}>
          Delete project
        </Button>
      }
    >
      <Dialog open={asking} onOpenChange={setAsking}>
        <DialogContent size="md">
          <DialogHeader>
            <DialogTitle>Delete {name}?</DialogTitle>
            <DialogDescription>
              All versions of its schema are deleted for good. The rehearsals stay in the list,
              without a project.
            </DialogDescription>
          </DialogHeader>
          {remove.error ? (
            <Alert tone="danger" title="It could not be deleted">
              {remove.error.message}
            </Alert>
          ) : null}
          <DialogFooter>
            <Button variant="outline" onClick={() => setAsking(false)}>
              Keep it
            </Button>
            <Button
              variant="destructive"
              disabled={remove.isPending}
              onClick={() => remove.mutate()}
            >
              {remove.isPending ? "Deleting…" : "Delete project"}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </Card>
  );
}
