import type { ReactNode } from "react";
import { Alert, Button, buttonVariants, GitBranchIcon, Spinner } from "@rehearsal/ui";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, Navigate, useNavigate, useSearchParams } from "react-router";
import { api } from "@/lib/api";
import { Brand } from "@/lib/brand";
import { useMe } from "@/lib/use-me";

const problems: Record<string, string> = {
  expired: "The sign-in took too long, or it began in another window. Please start again.",
  cancelled: "You cancelled the sign-in at GitHub.",
  github: "GitHub did not confirm who you are. Please try again.",
  not_invited: "This GitHub account has no access yet. Ask an owner of the team for an invitation.",
  invitation_over: "This invitation does not work any more. Ask for a new one.",
  other_account: "This invitation is for another GitHub account.",
};

export function SignInPage() {
  const [params] = useSearchParams();
  // The server checks this too, for the way through GitHub.
  const wanted = params.get("next") ?? "/";
  const next = /^\/(?![/\\])/.test(wanted) ? wanted : "/";
  const problem = params.get("problem");
  const me = useMe();
  // After a session has ended, the old answer is still there, next to the error.
  if (me.data && !me.error) return <Navigate to={next} replace />;

  return (
    <Entrance title="Sign in" heading="Sign in to Rehearsal">
      {problem ? (
        <Alert tone="danger" title="You are not signed in">
          {problems[problem] ?? "Something went wrong on our side. Please try again."}
        </Alert>
      ) : null}
      <Ways next={next} />
      <p className="border-t border-border pt-5 text-muted">
        Just looking?{" "}
        <Link
          to="/sample"
          className="font-medium text-foreground underline underline-offset-4 hover:text-accent"
        >
          See a sample report
        </Link>
        . It needs no account.
      </p>
    </Entrance>
  );
}

type EntranceProps = { title: string; heading: string; children: ReactNode };

/** The frame of the pages that need no account. */
export function Entrance({ title, heading, children }: EntranceProps) {
  return (
    <div className="grid min-h-dvh bg-surface text-sm text-foreground md:grid-cols-2">
      <title>{`${title} · Rehearsal`}</title>
      <main className="flex flex-col p-6 md:p-10">
        <Brand />
        <div className="m-auto flex w-full max-w-[380px] flex-col gap-5 py-12">
          <h1 className="font-display text-[32px] leading-[38px] font-semibold tracking-tight [overflow-wrap:anywhere]">
            {heading}
          </h1>
          {children}
        </div>
      </main>
      <aside className="hidden flex-col justify-center gap-12 overflow-hidden bg-accent p-10 text-accent-foreground md:flex">
        <p className="max-w-[14ch] font-display text-[40px] leading-[46px] font-semibold tracking-tight">
          See what a migration blocks before your users do.
        </p>
        <Picture />
      </aside>
    </div>
  );
}

/** The buttons that let somebody in. */
export function Ways({ next }: { next: string }) {
  const {
    data: ways,
    error,
    refetch,
  } = useQuery({
    queryKey: ["sign-in-options"],
    queryFn: ({ signal }) => api.signInOptions(signal),
    staleTime: Infinity,
  });
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const local = useMutation({
    mutationFn: () => api.signInLocally(),
    onSuccess: async () => {
      await queryClient.resetQueries({ queryKey: ["me"] });
      await navigate(next, { replace: true });
    },
  });

  if (error) {
    return (
      <Alert
        tone="danger"
        title="The server does not answer"
        action={
          <Button size="sm" variant="outline" onClick={() => void refetch()}>
            Try again
          </Button>
        }
      >
        {error.message}
      </Alert>
    );
  }
  if (!ways) return <Spinner size="sm" label="Loading" />;
  return (
    <>
      {ways.github ? (
        <>
          <p className="text-[15px] leading-6 text-muted">
            Use the GitHub account your team works with.
          </p>
          {/* A real page change, because GitHub has to answer the browser. */}
          <a
            href={`/api/v1/auth/github?next=${encodeURIComponent(next)}`}
            className={buttonVariants({ className: "w-full" })}
          >
            <GitBranchIcon size={16} />
            Continue with GitHub
          </a>
          <p className="text-subtle">
            We read your name, your picture and your email address. We cannot see your code.
          </p>
        </>
      ) : null}
      {ways.local ? (
        <>
          <Button
            variant={ways.github ? "outline" : "primary"}
            className="w-full"
            disabled={local.isPending}
            onClick={() => local.mutate()}
          >
            {local.isPending ? "Signing in…" : "Continue as local developer"}
          </Button>
          <p className="text-subtle">
            This account needs no password. It exists only on your own machine, for development.
          </p>
        </>
      ) : null}
      {local.error ? (
        <Alert tone="danger" title="That did not work">
          {local.error.message}
        </Alert>
      ) : null}
    </>
  );
}

const rows = [0, 1, 2, 3, 4];

/** A lock timeline: the migration in dark, and the requests that wait for it. */
function Picture() {
  const bar = "absolute inset-y-0 rounded-md";
  return (
    <div aria-hidden className="-mr-20 flex flex-col gap-3.5">
      <div className="relative h-[26px]">
        <span className={`${bar} left-[34%] w-[38%] bg-[#0f2530]`} />
      </div>
      {rows.map((row) => (
        <div key={row} className="relative h-[26px]">
          <span className={`${bar} left-0 w-[33%] bg-white/30`} />
          <span className={`${bar} left-[34%] w-[38%] bg-white`} />
          <span className={`${bar} left-[73%] w-[27%] bg-white/30`} />
        </div>
      ))}
      {[0, 1].map((row) => (
        <div key={row} className="relative h-[26px]">
          <span className={`${bar} inset-x-0 bg-white/30`} />
        </div>
      ))}
    </div>
  );
}
