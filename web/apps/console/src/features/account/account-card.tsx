import { Avatar, Button, LogOutIcon, Tooltip } from "@rehearsal/ui";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "react-router";
import { api } from "@/lib/api";
import { useMe } from "./use-me";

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
  const { user, organization } = me;
  return (
    <div className="flex items-center gap-2.5 border-t border-border px-1.5 pt-3">
      <Avatar size="sm" src={user.avatarUrl} alt={user.name} />
      <div className="min-w-0 flex-1">
        <div className="truncate font-medium">{user.name}</div>
        <div className="truncate text-xs text-muted">{organization.name}</div>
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
