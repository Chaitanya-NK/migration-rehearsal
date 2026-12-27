import { type ReactNode, useState } from "react";
import type { Invitation, Role, TeamMember } from "@rehearsal/api-client";
import {
  Alert,
  Avatar,
  Badge,
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Select,
  Spinner,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@rehearsal/ui";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "@/lib/api";
import { Card } from "@/lib/card";
import { ago, count, exactTime } from "@/lib/format";
import { Page } from "@/lib/page";
import { useMe } from "@/lib/use-me";
import { InvitePeople } from "./invite-people";
import { roleName, roles } from "./roles";

/** Who works together, and who may still join. */
export function TeamPage() {
  const me = useMe().data;
  const { data, error } = useQuery({
    queryKey: ["team"],
    queryFn: ({ signal }) => api.team(signal),
    refetchInterval: 30_000,
  });
  const owner = me?.role === "owner";
  const people = data?.members.length;
  return (
    <Page
      title="Team"
      description={
        people && me
          ? `${count(people)} ${people === 1 ? "person" : "people"} in ${me.organization.name}`
          : "The people you work with."
      }
      actions={owner ? <InvitePeople /> : null}
    >
      {error ? (
        <Alert tone="danger" title="The team could not be loaded">
          {error.message}
        </Alert>
      ) : null}
      {data && me ? (
        <>
          <Members members={data.members} owner={owner} myID={me.user.id} />
          {data.invitations.length > 0 ? <Invitations invitations={data.invitations} /> : null}
        </>
      ) : error ? null : (
        <Spinner size="sm" label="Loading the team" />
      )}
    </Page>
  );
}

type MembersProps = { members: TeamMember[]; owner: boolean; myID: string };

function Members({ members, owner, myID }: MembersProps) {
  const queryClient = useQueryClient();
  const change = useMutation({
    mutationFn: ({ id, role }: { id: string; role: Role }) => api.changeRole(id, role),
    // Also after a problem, so that the old role comes back.
    onSettled: (_data, _error, { id }) => {
      if (id === myID) void queryClient.invalidateQueries({ queryKey: ["me"] });
      return queryClient.invalidateQueries({ queryKey: ["team"] });
    },
  });
  return (
    <Card title="People">
      {change.error ? (
        <Alert tone="danger" title="The role stays as it was">
          {change.error.message}
        </Alert>
      ) : null}
      <Table withBorder={false} wrapperClassName="-mx-5 w-auto border-t border-border">
        <TableHead>
          <TableRow className="bg-surface-raised">
            <TableHeader className="pl-5">Name</TableHeader>
            <TableHeader>Role</TableHeader>
            <TableHeader className="hidden text-right md:table-cell">Rehearsals</TableHeader>
            <TableHeader className="hidden md:table-cell">Last active</TableHeader>
            <TableHeader className="pr-5">
              <span className="sr-only">Actions</span>
            </TableHeader>
          </TableRow>
        </TableHead>
        <TableBody>
          {members.map(({ user, role, rehearsals, activeAt }) => {
            const mine = user.id === myID;
            return (
              <TableRow key={user.id}>
                <TableCell className="pl-5">
                  <span className="flex items-center gap-3">
                    <Avatar
                      size="sm"
                      src={user.avatarUrl}
                      alt={user.name}
                      className="max-sm:hidden"
                    />
                    <span className="min-w-0">
                      <span className="flex flex-wrap items-center gap-2 font-medium">
                        {user.name}
                        {mine ? <Badge variant="neutral">You</Badge> : null}
                      </span>
                      <span className="block text-xs text-subtle [overflow-wrap:anywhere]">
                        {user.login}
                      </span>
                    </span>
                  </span>
                </TableCell>
                <TableCell>
                  {owner ? (
                    <Select
                      size="sm"
                      aria-label={`Role of ${user.name}`}
                      options={roles}
                      value={role}
                      disabled={change.isPending}
                      onValueChange={(next) => change.mutate({ id: user.id, role: next as Role })}
                      className="w-[116px]"
                    />
                  ) : (
                    roleName(role)
                  )}
                </TableCell>
                <TableCell className="hidden text-right font-mono text-[13px] md:table-cell">
                  {count(rehearsals)}
                </TableCell>
                <TableCell className="hidden whitespace-nowrap text-muted md:table-cell">
                  {activeAt ? <time title={exactTime(activeAt)}>{ago(activeAt)}</time> : "Never"}
                </TableCell>
                <TableCell className="pr-5 text-right">
                  {mine ? (
                    <Leave id={user.id} />
                  ) : owner ? (
                    <Remove id={user.id} name={user.name} />
                  ) : null}
                </TableCell>
              </TableRow>
            );
          })}
        </TableBody>
      </Table>
    </Card>
  );
}

function Remove({ id, name }: { id: string; name: string }) {
  const queryClient = useQueryClient();
  return (
    <Ask
      action="Remove"
      label={`Remove ${name}`}
      title={`Remove ${name}?`}
      run={() => api.removeMember(id)}
      done={() => queryClient.invalidateQueries({ queryKey: ["team"] })}
    >
      They lose access at once. Their rehearsals stay. You can invite them again.
    </Ask>
  );
}

function Leave({ id }: { id: string }) {
  return (
    <Ask
      action="Leave"
      label="Leave the team"
      title="Leave this team?"
      run={() => api.removeMember(id)}
      // A fresh start: they may be in another team now, or in none.
      done={() => window.location.assign("/")}
    >
      You lose access at once. Only an owner can invite you again.
    </Ask>
  );
}

type AskProps = {
  action: string;
  label: string;
  title: string;
  run: () => Promise<void>;
  done: () => unknown;
  children: ReactNode;
};

function Ask({ action, label, title, run, done, children }: AskProps) {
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

function Invitations({ invitations }: { invitations: Invitation[] }) {
  const queryClient = useQueryClient();
  const revoke = useMutation({
    mutationFn: (id: string) => api.revokeInvitation(id),
    onSettled: () => queryClient.invalidateQueries({ queryKey: ["team"] }),
  });
  return (
    <Card title="Open invitations" description="Nobody has used these links yet.">
      {revoke.error ? (
        <Alert tone="danger" title="That did not work">
          {revoke.error.message}
        </Alert>
      ) : null}
      <ul className="-my-1 flex flex-col divide-y divide-border">
        {invitations.map(({ id, login, role, invitedBy, createdAt, expiresAt }) => (
          <li key={id} className="flex items-center gap-3 py-3">
            <div className="min-w-0 flex-1">
              <div className="font-medium [overflow-wrap:anywhere]">
                {login ?? "Anybody with the link"}
              </div>
              <div className="text-xs text-subtle">
                {roleName(role)}, created {ago(createdAt)}
                {invitedBy ? ` by ${invitedBy}` : ""}, works until {exactTime(expiresAt)}
              </div>
            </div>
            <Button
              variant="outline"
              size="sm"
              aria-label={`Revoke the invitation for ${login ?? "anybody"}`}
              disabled={revoke.isPending}
              onClick={() => revoke.mutate(id)}
            >
              Revoke
            </Button>
          </li>
        ))}
      </ul>
    </Card>
  );
}
