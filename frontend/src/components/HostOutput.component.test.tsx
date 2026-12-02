import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { JobHostState } from "@/gen/rcm/v1/jobs_pb";
import { SettingsService } from "@/gen/rcm/v1/settings_pb";
import type { HostRun } from "@/lib/jobState";
import { renderWithProviders } from "@/test/render";
import { HostOutput } from "./HostOutput";

vi.mock("sonner", () => ({ toast: { error: vi.fn(), success: vi.fn() } }));

const run = (extra: Partial<HostRun> = {}): HostRun => ({
  hostname: "pc-01",
  state: JobHostState.OK,
  bytesDone: 0n,
  bytesTotal: 0n,
  bytes: 0n,
  message: "",
  errorCode: "",
  error: "",
  stdout: "",
  stderr: "",
  ...extra,
});

describe("HostOutput", () => {
  it("shows No output for an empty run", () => {
    renderWithProviders(<HostOutput run={run()} />);
    expect(screen.getByText("No output.")).toBeInTheDocument();
  });

  it("shows stdout, stderr, exit code and size", () => {
    renderWithProviders(
      <HostOutput run={run({ stdout: "hello", stderr: "oops", exitCode: 2, bytes: 2048n })} />,
    );
    expect(screen.getByText("hello")).toBeInTheDocument();
    expect(screen.getByText("oops")).toBeInTheDocument();
    expect(screen.getByText("exit 2")).toBeInTheDocument();
    expect(screen.getByText("2.0 KB")).toBeInTheDocument();
    expect(screen.queryByText("No output.")).not.toBeInTheDocument();
  });

  it("explains an error code and shows the error text", () => {
    renderWithProviders(
      <HostOutput run={run({ state: JobHostState.FAILED, errorCode: "TIMEOUT", error: "late" })} />,
    );
    expect(screen.getByText("The host did not finish in time.")).toBeInTheDocument();
    expect(screen.getByText("late")).toBeInTheDocument();
  });

  it("offers Trust new key only for HOST_KEY_CHANGED with an endpoint", async () => {
    const forget = vi.fn(() => ({}));
    const failed = run({ state: JobHostState.FAILED, errorCode: "HOST_KEY_CHANGED" });
    const { unmount } = renderWithProviders(<HostOutput run={failed} />);
    expect(screen.queryByRole("button", { name: /Trust new key/ })).not.toBeInTheDocument();
    unmount();
    renderWithProviders(<HostOutput run={failed} endpoint="10.0.0.1:22" />, {
      routes: (r) => r.service(SettingsService, { forgetKnownHost: forget }),
    });
    await userEvent.click(screen.getByRole("button", { name: /Trust new key/ }));
    await waitFor(() => expect(forget).toHaveBeenCalledTimes(1));
    const req = (forget.mock.calls[0] as unknown[])[0] as { endpoint: string };
    expect(req.endpoint).toBe("10.0.0.1:22");
  });
});
