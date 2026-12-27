import { useState } from "react";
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
  PlusIcon,
  SegmentedControl,
  Select,
} from "@rehearsal/ui";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { api } from "@/lib/api";

export function CreateToken() {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button onClick={() => setOpen(true)}>
        <PlusIcon size={16} />
        Create token
      </Button>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent size="md">
          {open ? <Form onClose={() => setOpen(false)} /> : null}
        </DialogContent>
      </Dialog>
    </>
  );
}

const lengths = [
  { value: "30", label: "30 days" },
  { value: "90", label: "90 days" },
  { value: "365", label: "1 year" },
];
const abilities = [
  { value: "run", label: "Start rehearsals" },
  { value: "read", label: "Only read" },
];

function Form({ onClose }: { onClose: () => void }) {
  const [name, setName] = useState("");
  const [ability, setAbility] = useState("run");
  const [days, setDays] = useState("90");
  const queryClient = useQueryClient();
  const create = useMutation({
    mutationFn: () => api.createToken({ name, canRun: ability === "run", days: Number(days) }),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["tokens"] }),
  });

  if (create.data) {
    const { secret, token } = create.data;
    return (
      <>
        <DialogHeader>
          <DialogTitle>Copy your new token</DialogTitle>
          <DialogDescription>
            {`You cannot see the secret of ${token.name} again, because we store only a hash of it.`}
          </DialogDescription>
        </DialogHeader>
        <div className="flex items-center gap-2">
          <Input
            readOnly
            aria-label="Token"
            value={secret}
            className="font-mono text-[13px]"
            onFocus={(event) => event.target.select()}
          />
          <CopyButton value={secret} label="Copy" className="shrink-0" />
        </div>
        <p className="text-xs text-subtle">
          Keep it like a password: in the secrets of your CI or in your .env file, never in Git.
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
        create.mutate();
      }}
    >
      <DialogHeader>
        <DialogTitle>Create a token</DialogTitle>
        <DialogDescription>
          It works for you, in this team. It can never manage people, projects or other tokens.
        </DialogDescription>
      </DialogHeader>
      <Field label="Name" htmlFor="token-name" hint="Where will you use it?">
        <Input
          id="token-name"
          value={name}
          maxLength={60}
          autoComplete="off"
          placeholder="CI pipeline"
          onChange={(event) => setName(event.target.value)}
        />
      </Field>
      <Field
        label="Can do"
        hint={
          ability === "run"
            ? "Start and cancel rehearsals, and upload schemas."
            : "Read projects, rehearsals and reports."
        }
      >
        <SegmentedControl
          aria-label="Can do"
          options={abilities}
          defaultValue="run"
          value={ability}
          onValueChange={setAbility}
        />
      </Field>
      <Field label="Works for">
        <Select aria-label="Works for" options={lengths} value={days} onValueChange={setDays} />
      </Field>
      {create.error ? (
        <Alert tone="danger" title="There is no token yet">
          {create.error.message}
        </Alert>
      ) : null}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          Cancel
        </Button>
        <Button type="submit" disabled={!name.trim() || create.isPending}>
          {create.isPending ? "Creating…" : "Create token"}
        </Button>
      </DialogFooter>
    </form>
  );
}
