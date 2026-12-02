import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { AccountRole, AccountService } from "@/gen/rcm/v1/accounts_pb";
import { SessionService } from "@/gen/rcm/v1/session_pb";
import { useUnlockStore } from "@/stores/unlock";
import { renderWithProviders } from "@/test/render";
import { SessionBar } from "./SessionBar";

vi.mock("sonner", () => ({ toast: { error: vi.fn(), success: vi.fn() } }));

beforeEach(() => useUnlockStore.getState().finish(false));

function setup(unlocked: boolean, lock = vi.fn(() => ({}))) {
  const expires = Math.floor(Date.now() / 1000) + 10 * 60 - 5;
  renderWithProviders(<SessionBar />, {
    routes: (r) => {
      r.service(AccountService, {
        listAccounts: () => ({
          accounts: [
            { id: 1n, label: "Admin", username: "root", role: AccountRole.MANAGE },
            { id: 2n, label: "Student", username: "stu", role: AccountRole.TARGET },
          ],
        }),
      });
      r.service(SessionService, {
        getSessionState: () => ({
          sessions: [
            {
              accountId: 1n,
              unlocked,
              expiresAt: unlocked ? { seconds: BigInt(expires), nanos: 0 } : undefined,
            },
          ],
        }),
        lock,
      });
    },
  });
  return lock;
}

describe("SessionBar", () => {
  it("shows a locked manage account and requests unlock on click", async () => {
    setup(false);
    const badge = await screen.findByText("Admin: locked");
    expect(screen.queryByText(/Student/)).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Lock" })).toBeDisabled();
    await userEvent.click(badge);
    expect(useUnlockStore.getState().accountId).toBe(1n);
  });

  it("shows minutes left and locks", async () => {
    const lock = setup(true);
    expect(await screen.findByText("Admin: unlocked, 10 min")).toBeInTheDocument();
    const btn = screen.getByRole("button", { name: "Lock" });
    await waitFor(() => expect(btn).toBeEnabled());
    await userEvent.click(btn);
    await waitFor(() => expect(lock).toHaveBeenCalledTimes(1));
  });
});
