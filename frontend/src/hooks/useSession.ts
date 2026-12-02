import { useQuery } from "@connectrpc/connect-query";
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { SessionService } from "@/gen/rcm/v1/session_pb";

export const SESSION_POLL_MS = 30_000;

/** Lock state of all accounts. Polled; invalidated after unlock / lock. */
export function useSessionState() {
  const q = useQuery(
    SessionService.method.getSessionState,
    {},
    { refetchInterval: SESSION_POLL_MS },
  );
  const byAccount = new Map<bigint, { unlocked: boolean; expiresAt?: Date }>();
  for (const s of q.data?.sessions ?? []) {
    byAccount.set(s.accountId, {
      unlocked: s.unlocked,
      expiresAt: s.expiresAt ? timestampDate(s.expiresAt) : undefined,
    });
  }
  return { ...q, byAccount };
}
