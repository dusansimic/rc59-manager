import { Code, ConnectError } from "@connectrpc/connect";
import { toast } from "sonner";

/** Short, readable text for any thrown value. */
export function errorMessage(e: unknown): string {
  if (e instanceof ConnectError) {
    if (e.code === Code.Unavailable) return "Backend is not reachable.";
    if (e.code === Code.Unauthenticated) return "Session expired. Open the app link again.";
    return e.rawMessage || e.message;
  }
  if (e instanceof Error) return e.message;
  return String(e);
}

/** True when a job or call failed because a password is not unlocked. */
export function isLockedError(e: unknown): boolean {
  return (
    e instanceof ConnectError &&
    e.code === Code.FailedPrecondition &&
    e.rawMessage.startsWith("LOCKED")
  );
}

export function toastError(e: unknown, title?: string) {
  const msg = errorMessage(e);
  toast.error(title ? `${title}: ${msg}` : msg);
}
