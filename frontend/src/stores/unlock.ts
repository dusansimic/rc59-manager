import { create } from "zustand";

interface UnlockState {
  /** Account shown in the dialog. null = dialog closed. */
  accountId: bigint | null;
  /**
   * Open the unlock dialog for an account.
   * Resolves true after a successful unlock, false when the user cancels.
   * Call it when a job returns FailedPrecondition / LOCKED, then retry the job on true.
   */
  request: (accountId: bigint) => Promise<boolean>;
  /** Used by the dialog. Closes it and settles the pending promise. */
  finish: (ok: boolean) => void;
}

let pending: ((ok: boolean) => void) | null = null;

export const useUnlockStore = create<UnlockState>()((set) => ({
  accountId: null,
  request: (accountId) => {
    // A new request replaces the old one; the old caller gets false.
    pending?.(false);
    return new Promise<boolean>((resolve) => {
      pending = resolve;
      set({ accountId });
    });
  },
  finish: (ok) => {
    const p = pending;
    pending = null;
    set({ accountId: null });
    p?.(ok);
  },
}));
