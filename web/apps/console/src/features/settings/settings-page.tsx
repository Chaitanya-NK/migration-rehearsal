import { useState } from "react";
import type { TeamSettings } from "@rehearsal/api-client";
import {
  Alert,
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Field,
  Input,
  Select,
  Spinner,
} from "@rehearsal/ui";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "@/lib/api";
import { Card } from "@/lib/card";
import { Page } from "@/lib/page";
import { useMe } from "@/lib/use-me";
import { EmailMe } from "./email-me";

/** What the owners decide for the whole team. */
export function SettingsPage() {
  const owner = useMe().data?.role === "owner";
  const { data, error } = useQuery({
    queryKey: ["team-settings"],
    queryFn: ({ signal }) => api.teamSettings(signal),
  });
  return (
    <Page title="Settings" description={data ? `For everybody in ${data.name}` : "For your team"}>
      {error ? (
        <Alert tone="danger" title="The settings could not be loaded">
          {error.message}
        </Alert>
      ) : null}
      {data ? (
        <div className="flex max-w-[800px] flex-col gap-6">
          <General settings={data} owner={owner} />
          <EmailMe />
          {owner ? <DeleteTeam name={data.name} /> : null}
        </div>
      ) : error ? null : (
        <Spinner size="sm" label="Loading the settings" />
      )}
    </Page>
  );
}

const choices = [3, 6, 12, 24];

function General({ settings, owner }: { settings: TeamSettings; owner: boolean }) {
  const [name, setName] = useState(settings.name);
  const [keepMonths, setKeepMonths] = useState(settings.keepMonths);
  const queryClient = useQueryClient();
  const save = useMutation({
    mutationFn: () => api.changeTeamSettings({ name, keepMonths }),
    onSuccess: (saved) => {
      queryClient.setQueryData(["team-settings"], saved);
      setName(saved.name);
      void queryClient.invalidateQueries({ queryKey: ["me"] });
    },
  });
  const changed = name !== settings.name || keepMonths !== settings.keepMonths;
  const options = [...new Set([...choices, settings.keepMonths])]
    .sort((a, b) => a - b)
    .map((months) => ({ value: String(months), label: `${months} months` }));
  return (
    <Card title="Team" description={owner ? undefined : "Only an owner can change these."}>
      <form
        inert={!owner}
        className="flex flex-col gap-5"
        onSubmit={(event) => {
          event.preventDefault();
          save.mutate();
        }}
      >
        <div className="grid gap-5 sm:grid-cols-2">
          <Field label="Name" htmlFor="team-name" hint="People see it in their invitation.">
            <Input
              id="team-name"
              value={name}
              maxLength={60}
              onChange={(event) => setName(event.target.value)}
            />
          </Field>
          <Field label="Keep reports for" hint="Older rehearsals are deleted for good.">
            <Select
              aria-label="Keep reports for"
              options={options}
              value={String(keepMonths)}
              onValueChange={(months) => setKeepMonths(Number(months))}
            />
          </Field>
        </div>
        {keepMonths < settings.keepMonths ? (
          <Alert
            tone="warning"
            title={`Rehearsals older than ${keepMonths} months will be deleted within an hour`}
          />
        ) : null}
        {save.error ? (
          <Alert tone="danger" title="The changes were not saved">
            {save.error.message}
          </Alert>
        ) : null}
        {owner ? (
          <Button type="submit" className="self-start" disabled={!changed || save.isPending}>
            {save.isPending ? "Saving…" : changed ? "Save changes" : "Saved"}
          </Button>
        ) : null}
      </form>
    </Card>
  );
}

function DeleteTeam({ name }: { name: string }) {
  const [asking, setAsking] = useState(false);
  const [typed, setTyped] = useState("");
  const remove = useMutation({
    mutationFn: () => api.deleteTeam(typed),
    // A fresh start: they may be in another team now, or in none.
    onSuccess: () => window.location.assign("/"),
  });
  return (
    <Card
      title="Delete this team"
      description="Every project, rehearsal, report and token goes away, for everybody."
      aside={
        <Button
          variant="destructive"
          size="sm"
          onClick={() => {
            setTyped("");
            remove.reset();
            setAsking(true);
          }}
        >
          Delete team
        </Button>
      }
    >
      <Dialog open={asking} onOpenChange={setAsking}>
        <DialogContent size="md">
          <form
            className="contents"
            onSubmit={(event) => {
              event.preventDefault();
              remove.mutate();
            }}
          >
            <DialogHeader>
              <DialogTitle>Delete {name}?</DialogTitle>
              <DialogDescription>
                Nobody can undo this. Everybody in the team loses access at once.
              </DialogDescription>
            </DialogHeader>
            <Field label={`Type ${name} to go on`} htmlFor="confirm-name">
              <Input
                id="confirm-name"
                value={typed}
                autoComplete="off"
                onChange={(event) => setTyped(event.target.value)}
              />
            </Field>
            {remove.error ? (
              <Alert tone="danger" title="The team was not deleted">
                {remove.error.message}
              </Alert>
            ) : null}
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setAsking(false)}>
                Keep it
              </Button>
              <Button
                type="submit"
                variant="destructive"
                disabled={typed !== name || remove.isPending}
              >
                {remove.isPending ? "Deleting…" : "Delete team"}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </Card>
  );
}
