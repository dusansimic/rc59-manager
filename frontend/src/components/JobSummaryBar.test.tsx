import { create } from "@bufbuild/protobuf";
import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { JobHostState, JobKind, JobSchema, JobStatus } from "@/gen/rcm/v1/jobs_pb";
import type { HostRun, JobView } from "@/lib/jobState";
import { renderWithRouter } from "@/test/render";
import { JobSummaryBar } from "./JobSummaryBar";

const run = (hostname: string, state: JobHostState, extra: Partial<HostRun> = {}): HostRun => ({
  hostname,
  state,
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

const view = (hosts: HostRun[], extra: Partial<JobView> = {}): JobView => ({
  jobId: 42n,
  status: JobStatus.RUNNING,
  hosts: new Map(hosts.map((h) => [h.hostname, h])),
  finished: false,
  ...extra,
});

function setup(v: JobView, cancelling = false) {
  const onCancel = vi.fn();
  const onDismiss = vi.fn();
  renderWithRouter(
    <JobSummaryBar view={v} onCancel={onCancel} onDismiss={onDismiss} cancelling={cancelling} />,
  );
  return { onCancel, onDismiss };
}

describe("JobSummaryBar", () => {
  it("shows progress, Cancel and a details link for a running job", async () => {
    const { onCancel } = setup(
      view([run("a", JobHostState.OK), run("b", JobHostState.RUNNING)], {
        job: create(JobSchema, { id: 42n, kind: JobKind.PUSH }),
      }),
    );
    expect(screen.getByText("Push")).toBeInTheDocument();
    expect(screen.getByText("1/2 ok · 1 running")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /Details/ })).toHaveAttribute("href", "/jobs/42");
    expect(screen.queryByRole("button", { name: /Clear/ })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(onCancel).toHaveBeenCalledTimes(1);
  });

  it("disables Cancel while cancelling", () => {
    setup(view([run("a", JobHostState.RUNNING)]), true);
    expect(screen.getByRole("button", { name: "Cancel" })).toBeDisabled();
  });

  it("shows status and Clear for a finished job", async () => {
    const { onDismiss } = setup(
      view([run("a", JobHostState.OK)], { finished: true, status: JobStatus.DONE }),
    );
    expect(screen.getByText("Done")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Cancel" })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: /Clear/ }));
    expect(onDismiss).toHaveBeenCalledTimes(1);
  });

  it("shows the failure hint when hosts failed", () => {
    setup(
      view([run("a", JobHostState.FAILED, { errorCode: "TIMEOUT" })], {
        finished: true,
        status: JobStatus.FAILED,
      }),
    );
    expect(screen.getByText(/Click a host to see its output/)).toBeInTheDocument();
    expect(screen.queryByText(/Password wrong/)).not.toBeInTheDocument();
  });

  it("warns about a wrong password", () => {
    setup(
      view([run("a", JobHostState.FAILED, { errorCode: "AUTH_FAILED" })], {
        finished: true,
        status: JobStatus.FAILED,
      }),
    );
    expect(screen.getByText(/Password wrong/)).toBeInTheDocument();
  });

  it("shows the collect folder for a finished collect job", () => {
    setup(
      view([run("a", JobHostState.OK, { stdout: "saved to /data/job1/a\n" })], {
        finished: true,
        status: JobStatus.DONE,
        job: create(JobSchema, { id: 42n, kind: JobKind.COLLECT }),
      }),
    );
    expect(screen.getByTestId("collect-path")).toHaveTextContent("/data/job1");
  });

  it("hides the collect folder for a cancelled collect job", () => {
    setup(
      view([run("a", JobHostState.OK, { stdout: "saved to /data/job1/a\n" })], {
        finished: true,
        status: JobStatus.CANCELLED,
        job: create(JobSchema, { id: 42n, kind: JobKind.COLLECT }),
      }),
    );
    expect(screen.queryByTestId("collect-path")).not.toBeInTheDocument();
  });
});
