import type { NotificationsChange } from "@rehearsal/api-client";
import { Alert, Switch } from "@rehearsal/ui";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { api } from "@/lib/api";
import { Card } from "@/lib/card";
import { useNotifications } from "@/lib/use-notifications";

/** Everybody decides this for themselves. A switch works at once. */
export function EmailMe() {
  const { data } = useNotifications();
  const queryClient = useQueryClient();
  const change = useMutation({
    mutationFn: (part: NotificationsChange) => api.changeNotifications(part),
    onSuccess: (saved) => queryClient.setQueryData(["notifications"], saved),
  });
  if (!data?.available) return null;
  if (!data.email) {
    return (
      <Card title="Email me when">
        <p className="text-muted">
          GitHub does not tell us your email address. Sign out and in again, or ask an owner of this
          server to give the GitHub App read access to email addresses.
        </p>
      </Card>
    );
  }
  // Show the choice at once, and go back if it was not saved.
  const now = { ...data, ...(change.isPending ? change.variables : undefined) };
  return (
    <Card title="Email me when" description={`Only for you. We write to ${data.email}.`}>
      <div className="flex flex-col gap-5">
        <Switch
          label="A rehearsal is Dangerous"
          description="Any rehearsal in this team, also for pull requests"
          checked={now.dangerous}
          onCheckedChange={(dangerous) => change.mutate({ dangerous })}
        />
        <Switch
          label="A rehearsal I started is over"
          description="Whatever the verdict is"
          checked={now.mine}
          onCheckedChange={(mine) => change.mutate({ mine })}
        />
        <Switch
          label="A rehearsal has no result"
          description="Any rehearsal in this team that could not finish"
          checked={now.failed}
          onCheckedChange={(failed) => change.mutate({ failed })}
        />
      </div>
      {change.error ? (
        <Alert tone="danger" title="Your choice was not saved">
          {change.error.message}
        </Alert>
      ) : null}
    </Card>
  );
}
