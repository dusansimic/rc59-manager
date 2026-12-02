import { useMutation, useQuery } from "@connectrpc/connect-query";
import { Lock, LockOpen } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { AccountRole, AccountService } from "@/gen/rcm/v1/accounts_pb";
import { SessionService } from "@/gen/rcm/v1/session_pb";
import { useInvalidateAll } from "@/hooks/useInvalidate";
import { useNow } from "@/hooks/useNow";
import { useSessionState } from "@/hooks/useSession";
import { toastError } from "@/lib/errors";
import { useUnlockStore } from "@/stores/unlock";

/** Top bar: lock state badge per manage account and a Lock button. */
export function SessionBar() {
  const accounts = useQuery(AccountService.method.listAccounts, {});
  const session = useSessionState();
  const now = useNow();
  const invalidate = useInvalidateAll();
  const lock = useMutation(SessionService.method.lock, {
    onSuccess: invalidate,
    onError: (e) => toastError(e, "Lock failed"),
  });
  const manage = (accounts.data?.accounts ?? []).filter((a) => a.role === AccountRole.MANAGE);
  const anyUnlocked = manage.some((a) => session.byAccount.get(a.id)?.unlocked);

  return (
    <div className="flex items-center gap-2">
      {manage.map((a) => {
        const s = session.byAccount.get(a.id);
        const mins = s?.expiresAt
          ? Math.max(0, Math.ceil((s.expiresAt.getTime() - now) / 60_000))
          : null;
        return s?.unlocked ? (
          <Badge key={a.id.toString()} variant="secondary" className="gap-1 text-emerald-400">
            <LockOpen className="size-3" />
            {a.label}: unlocked{mins !== null ? `, ${mins} min` : ""}
          </Badge>
        ) : (
          <button
            key={a.id.toString()}
            type="button"
            title="Click to unlock"
            onClick={() => void useUnlockStore.getState().request(a.id)}
          >
            <Badge variant="outline" className="gap-1 text-amber-400">
              <Lock className="size-3" />
              {a.label}: locked
            </Badge>
          </button>
        );
      })}
      <Button
        size="sm"
        variant="outline"
        disabled={!anyUnlocked || lock.isPending}
        onClick={() => lock.mutate({})}
      >
        <Lock /> Lock
      </Button>
    </div>
  );
}
