import { Code, ConnectError } from "@connectrpc/connect";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { create } from "@bufbuild/protobuf";
import { JobParamsSchema } from "@/gen/rcm/v1/jobs_pb";
import { useUnlockStore } from "@/stores/unlock";

const jc = vi.hoisted(() => ({
  startPush: vi.fn(),
  startCollect: vi.fn(),
  startExec: vi.fn(),
  startClean: vi.fn(),
  startVerify: vi.fn(),
}));
vi.mock("@/lib/clients", () => ({ jobClient: jc }));

import { specFromParams, startJob } from "./startJob";

const base = { classroomId: 1n, hostIds: [1n, 2n], manageAccountId: 5n, targetAccountId: 6n };
const locked = () => new ConnectError("LOCKED: account", Code.FailedPrecondition);

beforeEach(() => {
  vi.clearAllMocks();
  useUnlockStore.getState().finish(false);
});

describe("startJob", () => {
  it.each([
    ["push", "startPush", { dest: "x" }],
    ["collect", "startCollect", { source: "x" }],
    ["exec", "startExec", { command: "ls" }],
    ["clean", "startClean", {}],
  ] as const)("calls %s", async (kind, method, params) => {
    jc[method].mockResolvedValue({ jobId: 11n });
    const id = await startJob(base, { kind, params } as never);
    expect(id).toBe(11n);
    expect(jc[method]).toHaveBeenCalledWith({ ...base, params });
  });

  it("calls verify with empty params", async () => {
    jc.startVerify.mockResolvedValue({ jobId: 3n });
    expect(await startJob(base, { kind: "verify" })).toBe(3n);
    expect(jc.startVerify).toHaveBeenCalledWith({ ...base, params: {} });
  });

  it("rethrows errors that are not LOCKED", async () => {
    jc.startVerify.mockRejectedValue(new ConnectError("x", Code.Internal));
    await expect(startJob(base, { kind: "verify" })).rejects.toThrow("x");
  });

  it("unlocks and retries on LOCKED", async () => {
    jc.startVerify.mockRejectedValueOnce(locked()).mockResolvedValueOnce({ jobId: 8n });
    const p = startJob(base, { kind: "verify" });
    await vi.waitFor(() => expect(useUnlockStore.getState().accountId).toBe(5n));
    useUnlockStore.getState().finish(true);
    expect(await p).toBe(8n);
    expect(jc.startVerify).toHaveBeenCalledTimes(2);
  });

  it("returns null when the unlock is cancelled", async () => {
    jc.startVerify.mockRejectedValue(locked());
    const p = startJob(base, { kind: "verify" });
    await vi.waitFor(() => expect(useUnlockStore.getState().accountId).toBe(5n));
    useUnlockStore.getState().finish(false);
    expect(await p).toBeNull();
    expect(jc.startVerify).toHaveBeenCalledTimes(1);
  });
});

describe("specFromParams", () => {
  it("returns null without params", () => {
    expect(specFromParams(undefined)).toBeNull();
    expect(specFromParams(create(JobParamsSchema))).toBeNull();
  });

  it("restores the kind and parameters", () => {
    const p = create(JobParamsSchema, {
      params: { case: "exec", value: { command: "ls" } },
    });
    const spec = specFromParams(p);
    expect(spec?.kind).toBe("exec");
    expect(spec && "params" in spec && spec.params).toMatchObject({ command: "ls" });
  });

  it.each(["push", "collect", "clean"] as const)("maps %s", (c) => {
    const p = create(JobParamsSchema, { params: { case: c, value: {} } as never });
    expect(specFromParams(p)?.kind).toBe(c);
  });

  it("maps verify", () => {
    const p = create(JobParamsSchema, { params: { case: "verify", value: {} } });
    expect(specFromParams(p)).toEqual({ kind: "verify" });
  });
});
