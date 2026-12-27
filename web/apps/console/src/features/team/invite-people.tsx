import { useState } from "react";
import type { Role } from "@rehearsal/api-client";
import {
  Alert,
  Button,
  CopyButton,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Field,
  Input,
  Select,
  UserPlusIcon,
} from "@rehearsal/ui";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { api } from "@/lib/api";
import { useNotifications } from "@/lib/use-notifications";
import { roles } from "./roles";

const hints: Record<Role, string> = {
  owner: "Owners can do everything, and manage the people.",
  member: "Members can start rehearsals and change projects.",
  viewer: "Viewers can only read.",
};

/** Creates a link, which the owner sends to somebody. */
export function InvitePeople() {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button onClick={() => setOpen(true)}>
        <UserPlusIcon size={16} />
        Invite somebody
      </Button>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent size="md">
          {open ? <Form onClose={() => setOpen(false)} /> : null}
        </DialogContent>
      </Dialog>
    </>
  );
}

function Form({ onClose }: { onClose: () => void }) {
  const [role, setRole] = useState<Role>("member");
  const [login, setLogin] = useState("");
  const [email, setEmail] = useState("");
  const canEmail = useNotifications().data?.available ?? false;
  const queryClient = useQueryClient();
  const invite = useMutation({
    mutationFn: () => api.invite({ role, login, ...(email.trim() ? { email } : undefined) }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["team"] }),
  });

  if (invite.data) {
    const { url, invitation } = invite.data;
    return (
      <>
        <DialogHeader>
          <DialogTitle>
            {invitation.email ? `We are writing to ${invitation.email}` : "Send them this link"}
          </DialogTitle>
          <DialogDescription>
            {invitation.email ? "You can also send them the link yourself. " : ""}
            It works for one person, for 7 days.{" "}
            {invitation.login
              ? `Only the GitHub account ${invitation.login} can use it.`
              : "Anybody who has it can use it, so send it only to them."}
          </DialogDescription>
        </DialogHeader>
        <div className="flex items-center gap-2">
          <Input
            readOnly
            aria-label="Invitation link"
            value={url}
            className="font-mono text-[13px]"
            onFocus={(event) => event.target.select()}
          />
          <CopyButton value={url} label="Copy" className="shrink-0" />
        </div>
        <p className="text-xs text-subtle">
          We cannot show it again. If you lose it, revoke it and create another one.
        </p>
        <DialogFooter>
          <Button onClick={onClose}>Done</Button>
        </DialogFooter>
      </>
    );
  }
  return (
    <form
      className="contents"
      onSubmit={(event) => {
        event.preventDefault();
        invite.mutate();
      }}
    >
      <DialogHeader>
        <DialogTitle>Invite somebody</DialogTitle>
        <DialogDescription>They get a link, and sign in with GitHub.</DialogDescription>
      </DialogHeader>
      <Field label="Role" hint={hints[role]}>
        <Select
          aria-label="Role"
          options={roles}
          value={role}
          onValueChange={(next) => setRole(next as Role)}
        />
      </Field>
      {canEmail ? (
        <Field
          label="Email address"
          htmlFor="invite-email"
          hint="We send the link there. Leave it empty to send it yourself."
        >
          <Input
            id="invite-email"
            type="email"
            value={email}
            autoComplete="off"
            placeholder="asha@example.com"
            onChange={(event) => setEmail(event.target.value)}
          />
        </Field>
      ) : null}
      <Field
        label="GitHub username"
        htmlFor="login"
        hint="Optional, but safer: the link then works only for this account."
      >
        <Input
          id="login"
          value={login}
          autoComplete="off"
          spellCheck={false}
          placeholder="asha-rao"
          onChange={(event) => setLogin(event.target.value)}
        />
      </Field>
      {invite.error ? (
        <Alert tone="danger" title="There is no link yet">
          {invite.error.message}
        </Alert>
      ) : null}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          Cancel
        </Button>
        <Button type="submit" disabled={invite.isPending}>
          {invite.isPending ? "Creating…" : email.trim() ? "Send invitation" : "Create link"}
        </Button>
      </DialogFooter>
    </form>
  );
}
