import type { Me } from "@rehearsal/api-client";
import {
  Avatar,
  Button,
  ChevronsUpDownIcon,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuTrigger,
  LogOutIcon,
  Tooltip,
} from "@rehearsal/ui";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "react-router";
import { api } from "@/lib/api";
import { useMe } from "@/lib/use-me";

/** Who is signed in, and the way out. */
export function AccountCard() {
  const { data: me } = useMe();
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const signOut = useMutation({
    mutationFn: () => api.signOut(),
    onSuccess: () => {
      queryClient.clear(); // the next person must not see any of this
      void navigate("/sign-in");
    },
  });
  if (!me) return null;
  const { user, organization, teams } = me;
  return (
    <div className="flex items-center gap-2.5 border-t border-border px-1.5 pt-3">
      <Avatar size="sm" src={user.avatarUrl} alt={user.name} />
      <div className="min-w-0 flex-1">
        <div className="truncate font-medium">{user.name}</div>
        <TeamSwitcher current={organization} teams={teams ?? []} />
      </div>
      <Tooltip content={signOut.error ? "That did not work. Try again." : "Sign out"}>
        <Button
          variant="ghost"
          size="icon"
          aria-label="Sign out"
          disabled={signOut.isPending}
          onClick={() => signOut.mutate()}
        >
          <LogOutIcon size={16} />
        </Button>
      </Tooltip>
    </div>
  );
}

type TeamSwitcherProps = { current: Me["organization"]; teams: Me["teams"] };

/** The name of the team. It is a menu for somebody with several teams. */
function TeamSwitcher({ current, teams }: TeamSwitcherProps) {
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const change = useMutation({
    mutationFn: (id: string) => api.switchTeam(id),
    onSuccess: async () => {
      await navigate("/"); // this page may belong to the old team
      await queryClient.resetQueries();
    },
  });
  if (teams.length < 2) return <div className="truncate text-xs text-muted">{current.name}</div>;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label={`Team: ${current.name}. Change it`}
        disabled={change.isPending}
        className="flex max-w-full items-center gap-1 rounded text-xs text-muted hover:text-foreground focus-visible:ring-2 focus-visible:ring-foreground focus-visible:outline-none"
      >
        <span className="truncate">{change.isPending ? "Changing…" : current.name}</span>
        <ChevronsUpDownIcon size={12} className="shrink-0" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" side="top">
        <DropdownMenuLabel>Your teams</DropdownMenuLabel>
        <DropdownMenuRadioGroup value={current.id} onValueChange={(id) => change.mutate(id)}>
          {teams.map((team) => (
            <DropdownMenuRadioItem key={team.id} value={team.id}>
              {team.name}
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
