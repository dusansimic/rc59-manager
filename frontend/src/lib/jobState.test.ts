import { create } from "@bufbuild/protobuf";
import { describe, expect, it } from "vitest";
import {
  JobEventSchema,
  JobFinishedSchema,
  JobHostSchema,
  JobHostState,
  JobSchema,
  JobSnapshotSchema,
  JobStatus,
  WatchJobResponseSchema,
} from "@/gen/rcm/v1/jobs_pb";
import {
  applyMessage,
  cellStates,
  failedHostIds,
  hasPasswordFailure,
  summarize,
  summaryText,
  type JobView,
} from "./jobState";
import { isPasswordError } from "./jobErrors";

const J = 7n;

const snapshot = () =>
  create(WatchJobResponseSchema, {
    message: {
      case: "snapshot",
      value: create(JobSnapshotSchema, {
        job: create(JobSchema, {
          id: J,
          status: JobStatus.RUNNING,
          hosts: [
            create(JobHostSchema, { hostId: 1n, hostname: "rc101", state: JobHostState.PENDING }),
            create(JobHostSchema, { hostId: 2n, hostname: "rc102", state: JobHostState.PENDING }),
            create(JobHostSchema, { hostId: 3n, hostname: "rc103", state: JobHostState.PENDING }),
          ],
        }),
        events: [
          create(JobEventSchema, {
            jobId: J,
            hostname: "rc101",
            hostId: 1n,
            state: JobHostState.RUNNING,
            bytesDone: 50n,
            bytesTotal: 100n,
          }),
        ],
      }),
    },
  });

const event = (hostname: string, hostId: bigint, state: JobHostState, extra = {}) =>
  create(WatchJobResponseSchema, {
    message: {
      case: "event",
      value: create(JobEventSchema, { jobId: J, hostname, hostId, state, ...extra }),
    },
  });

describe("applyMessage", () => {
  it("builds the host map from a snapshot and its latest events", () => {
    const v = applyMessage(null, J, snapshot())!;
    expect(v.hosts.size).toBe(3);
    expect(v.hosts.get("rc101")?.state).toBe(JobHostState.RUNNING);
    expect(v.hosts.get("rc102")?.state).toBe(JobHostState.PENDING);
    expect(v.finished).toBe(false);
    expect(summaryText(summarize(v))).toBe("0/3 ok · 1 running · 2 queued");
  });

  it("applies events and counts states", () => {
    let v = applyMessage(null, J, snapshot());
    v = applyMessage(v, J, event("rc101", 1n, JobHostState.OK));
    v = applyMessage(v, J, event("rc102", 2n, JobHostState.RUNNING));
    v = applyMessage(
      v,
      J,
      event("rc103", 3n, JobHostState.FAILED, { errorCode: "UNREACHABLE", message: "no route" }),
    );
    const s = summarize(v!);
    expect(s).toMatchObject({ total: 3, ok: 1, running: 1, failed: 1, pending: 0 });
    expect(summaryText(s)).toBe("1/3 ok · 1 running · 1 failed");
    expect(v!.hosts.get("rc103")).toMatchObject({ errorCode: "UNREACHABLE", error: "no route" });
    expect(failedHostIds(v!)).toEqual([3n]);
  });

  it("ignores events of another job", () => {
    const v = applyMessage(null, J, snapshot());
    const other = create(WatchJobResponseSchema, {
      message: {
        case: "event",
        value: create(JobEventSchema, { jobId: 99n, hostname: "rc101", state: JobHostState.OK }),
      },
    });
    expect(applyMessage(v, J, other)).toBe(v);
  });

  it("adds hosts that are not in the snapshot", () => {
    const v = applyMessage(
      applyMessage(null, J, snapshot()),
      J,
      event("rc109", 9n, JobHostState.OK),
    );
    expect(v!.hosts.get("rc109")?.state).toBe(JobHostState.OK);
  });

  it("marks the job finished", () => {
    const fin = create(WatchJobResponseSchema, {
      message: {
        case: "jobFinished",
        value: create(JobFinishedSchema, { status: JobStatus.FAILED }),
      },
    });
    const v = applyMessage(applyMessage(null, J, snapshot()), J, fin)!;
    expect(v.finished).toBe(true);
    expect(v.status).toBe(JobStatus.FAILED);
  });

  it("detects a password failure", () => {
    const v = applyMessage(
      applyMessage(null, J, snapshot()),
      J,
      event("rc102", 2n, JobHostState.FAILED, { errorCode: "SUDO_BAD_PASSWORD" }),
    ) as JobView;
    expect(hasPasswordFailure(v, isPasswordError)).toBe(true);
  });
});

describe("cellStates", () => {
  it("maps host states and progress to grid cells by host id", () => {
    let v = applyMessage(null, J, snapshot());
    v = applyMessage(v, J, event("rc102", 2n, JobHostState.CANCELLED));
    const map = cellStates(v, [
      { id: 1n, hostname: "rc101" },
      { id: 2n, hostname: "rc102" },
      { id: 3n, hostname: "rc103" },
      { id: 4n, hostname: "rc104" },
    ]);
    expect(map.get(1n)).toEqual({ state: "running", progress: 0.5 });
    expect(map.get(2n)).toEqual({ state: "cancelled" });
    expect(map.get(3n)).toEqual({ state: "queued" });
    expect(map.has(4n)).toBe(false);
  });
});
