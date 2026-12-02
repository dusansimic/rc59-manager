import { Code, ConnectError } from "@connectrpc/connect";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { act } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { AccountRole, AccountService } from "@/gen/rcm/v1/accounts_pb";
import { SessionService } from "@/gen/rcm/v1/session_pb";
import { SettingsService } from "@/gen/rcm/v1/settings_pb";
import { renderWithProviders } from "@/test/render";
import { useUnlockStore } from "@/stores/unlock";
import { UnlockDialog } from "./UnlockDialog";

vi.mock("sonner", () => ({ toast: { error: vi.fn(), success: vi.fn() } }));

beforeEach(() => useUnlockStore.getState().finish(false));

function setup(unlock = vi.fn(() => ({}))) {
  renderWithProviders(<UnlockDialog />, {
    routes: (r) => {
      r.service(AccountService, {
        listAccounts: () => ({
          accounts: [{ id: 1n, label: "Admin", username: "root", role: AccountRole.MANAGE }],
        }),
      });
      r.service(SettingsService, { getSettings: () => ({ settings: { idleLockMin: 15 } }) });
      r.service(SessionService, { unlock });
    },
  });
  return unlock;
}

describe("UnlockDialog", () => {
  it("is closed without a request", () => {
    setup();
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  it("opens on request and resolves false on cancel", async () => {
    setup();
    let p!: Promise<boolean>;
    act(() => {
      p = useUnlockStore.getState().request(1n);
    });
    expect(await screen.findByRole("dialog", { name: "Unlock account" })).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await expect(p).resolves.toBe(false);
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  });

  it("shows the idle lock time from settings", async () => {
    setup();
    act(() => void useUnlockStore.getState().request(1n));
    expect(await screen.findByText(/after 15 minutes/)).toBeInTheDocument();
  });

  it("requires a password", async () => {
    const unlock = setup();
    act(() => void useUnlockStore.getState().request(1n));
    await userEvent.click(await screen.findByRole("button", { name: "Unlock" }));
    expect(await screen.findByText("Password is required")).toBeInTheDocument();
    expect(unlock).not.toHaveBeenCalled();
  });

  it("sends the password and resolves true", async () => {
    const unlock = setup();
    let p!: Promise<boolean>;
    act(() => {
      p = useUnlockStore.getState().request(1n);
    });
    await userEvent.type(await screen.findByLabelText("Password"), "secret");
    await userEvent.click(screen.getByRole("button", { name: "Unlock" }));
    await expect(p).resolves.toBe(true);
    expect(unlock).toHaveBeenCalledTimes(1);
    const req = (unlock.mock.calls[0] as unknown[])[0] as { accountId: bigint; password: string };
    expect(req.accountId).toBe(1n);
    expect(req.password).toBe("secret");
  });

  it("stays open when the unlock fails", async () => {
    const unlock = setup(
      vi.fn(() => {
        throw new ConnectError("wrong password", Code.InvalidArgument);
      }),
    );
    act(() => void useUnlockStore.getState().request(1n));
    await userEvent.type(await screen.findByLabelText("Password"), "bad");
    await userEvent.click(screen.getByRole("button", { name: "Unlock" }));
    await waitFor(() => expect(unlock).toHaveBeenCalled());
    expect(screen.getByRole("dialog")).toBeInTheDocument();
    expect(useUnlockStore.getState().accountId).toBe(1n);
  });
});
