import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { toast } from "sonner";
import { afterEach, describe, expect, it, vi } from "vitest";
import { JobHostState, JobStatus } from "@/gen/rcm/v1/jobs_pb";
import type { JobView } from "@/lib/jobState";
import { CollectPath } from "./CollectPath";

vi.mock("sonner", () => ({ toast: { error: vi.fn(), success: vi.fn() } }));
afterEach(() => vi.clearAllMocks());

const view = (stdout: string): JobView => ({
  jobId: 1n,
  status: JobStatus.DONE,
  finished: true,
  hosts: new Map([
    [
      "a",
      {
        hostname: "a",
        state: JobHostState.OK,
        bytesDone: 0n,
        bytesTotal: 0n,
        bytes: 0n,
        message: "",
        errorCode: "",
        error: "",
        stdout,
        stderr: "",
      },
    ],
  ]),
});

describe("CollectPath", () => {
  it("renders nothing without a saved path", () => {
    const { container } = render(<CollectPath view={view("nothing")} />);
    expect(container).toBeEmptyDOMElement();
  });

  it("shows the folder and copies it", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    const user = userEvent.setup();
    // userEvent.setup installs its own clipboard stub; replace writeText on it.
    Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
    render(<CollectPath view={view("saved to /data/j1/a")} />);
    expect(screen.getByTestId("collect-path")).toHaveTextContent("/data/j1");
    await user.click(screen.getByRole("button", { name: /Copy path/ }));
    expect(writeText).toHaveBeenCalledWith("/data/j1");
    await waitFor(() => expect(toast.success).toHaveBeenCalledWith("Path copied"));
  });

  it("shows an error toast when copy fails", async () => {
    const writeText = vi.fn().mockRejectedValue(new Error("no"));
    Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
    render(<CollectPath view={view("saved to /data/j1/a")} />);
    await userEvent.click(screen.getByRole("button", { name: /Copy path/ }));
    await waitFor(() => expect(toast.error).toHaveBeenCalledWith("Could not copy"));
  });
});
