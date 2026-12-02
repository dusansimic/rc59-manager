import { beforeEach, describe, expect, it } from "vitest";
import { useUnlockStore } from "./unlock";

beforeEach(() => {
  // Settle any pending request from an earlier test.
  useUnlockStore.getState().finish(false);
});

describe("useUnlockStore", () => {
  it("opens the dialog and resolves true on success", async () => {
    const p = useUnlockStore.getState().request(7n);
    expect(useUnlockStore.getState().accountId).toBe(7n);
    useUnlockStore.getState().finish(true);
    await expect(p).resolves.toBe(true);
    expect(useUnlockStore.getState().accountId).toBeNull();
  });

  it("resolves false when the user cancels", async () => {
    const p = useUnlockStore.getState().request(7n);
    useUnlockStore.getState().finish(false);
    await expect(p).resolves.toBe(false);
    expect(useUnlockStore.getState().accountId).toBeNull();
  });

  it("gives false to the old caller when a new request replaces it", async () => {
    const first = useUnlockStore.getState().request(1n);
    const second = useUnlockStore.getState().request(2n);
    await expect(first).resolves.toBe(false);
    expect(useUnlockStore.getState().accountId).toBe(2n);
    useUnlockStore.getState().finish(true);
    await expect(second).resolves.toBe(true);
  });

  it("finish without a request does nothing bad", () => {
    expect(() => useUnlockStore.getState().finish(true)).not.toThrow();
    expect(useUnlockStore.getState().accountId).toBeNull();
  });
});
