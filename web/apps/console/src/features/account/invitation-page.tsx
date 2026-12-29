import { ApiError, type InvitationView } from "@rehearsal/api-client";
import { Alert, Button, buttonVariants, Spinner } from "@rehearsal/ui";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useParams } from "react-router";
import { api } from "@/lib/api";
import { exactTime } from "@/lib/format";
import { useMe } from "@/lib/use-me";
import { Entrance, Ways } from "./sign-in-page";

const abilities = {
  owner: "You will be an owner. You can do everything, and manage the people.",
  member: "You will be a member. You can start rehearsals and change projects.",
  viewer: "You will be a viewer. You can read every report, but not start rehearsals.",
};

/** What somebody sees who opens the link of an invitation. */
export function InvitationPage() {
  const { token = "" } = useParams();
  const { data, error } = useQuery({
    queryKey: ["invitation", token],
    queryFn: ({ signal }) => api.invitation(token, signal),
    retry: (count, problem) => count < 2 && !(problem instanceof ApiError),
  });
  if (data) return <Welcome token={token} invitation={data} />;
  if (!error)
    return (
      <Entrance title="Invitation" heading="Your invitation">
        <Spinner size="sm" label="Loading" />
      </Entrance>
    );
  return (
    <Entrance title="Invitation" heading="This link does not work">
      <p className="text-[15px] leading-6 text-muted">{error.message}</p>
      <Link to="/" className={buttonVariants({ variant: "outline", className: "w-full" })}>
        Go to Rehearsal
      </Link>
    </Entrance>
  );
}

function Welcome({ token, invitation }: { token: string; invitation: InvitationView }) {
  const { team, role, login, invitedBy, expiresAt } = invitation;
  const me = useMe();
  const signedIn = me.data && !me.error;
  return (
    <Entrance title="Invitation" heading={`Join ${team}`}>
      <p className="text-[15px] leading-6 text-muted">
        {invitedBy ? `${invitedBy} invited you. ` : ""}
        {abilities[role]}
      </p>
      {login ? <p>This link is only for the GitHub account {login}.</p> : null}
      {signedIn ? (
        <Join token={token} team={team} name={me.data.user.name} />
      ) : me.isPending ? (
        <Spinner size="sm" label="Loading" />
      ) : (
        <Ways next={`/invite/${token}`} />
      )}
      <p className="text-xs text-subtle">
        The link works for one person, until {exactTime(expiresAt)}.
      </p>
    </Entrance>
  );
}

function Join({ token, team, name }: { token: string; team: string; name: string }) {
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const accept = useMutation({
    mutationFn: () => api.acceptInvitation(token),
    onSuccess: async () => {
      // Everything so far was about another team. This page keeps its invitation until it
      // is gone, because asking again would say that the link is used up.
      queryClient.removeQueries({ predicate: ({ queryKey }) => queryKey[0] !== "invitation" });
      await navigate("/");
    },
  });
  const leave = useMutation({
    mutationFn: () => api.signOut(),
    onSuccess: () => queryClient.resetQueries({ queryKey: ["me"] }),
  });
  const problem = accept.error ?? leave.error;
  return (
    <>
      <Button className="w-full" disabled={accept.isPending} onClick={() => accept.mutate()}>
        {accept.isPending ? "Joining…" : `Join as ${name}`}
      </Button>
      <Button variant="outline" disabled={leave.isPending} onClick={() => leave.mutate()}>
        Use another account
      </Button>
      {problem ? (
        <Alert tone="danger" title={`You did not join ${team}`}>
          {problem.message}
        </Alert>
      ) : null}
    </>
  );
}
