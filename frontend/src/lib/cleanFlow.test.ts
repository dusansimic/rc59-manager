import { describe, expect, it } from "vitest";
import {
  canDelete,
  cleanFlowReducer,
  cleanKey,
  initialCleanFlow,
  type CleanFlow,
} from "./cleanFlow";

const key = cleanKey({ path: "{home}/Desktop/x", mode: "contents", hostIds: [2n, 1n] });

const dryDone = (): CleanFlow => {
  let s = cleanFlowReducer(initialCleanFlow, { type: "start-dry", key, jobId: 5n });
  s = cleanFlowReducer(s, { type: "settle", jobId: 5n, ok: true, okHostIds: [1n, 2n] });
  return s;
};

describe("clean flow", () => {
  it("cannot delete before a dry run", () => {
    expect(canDelete(initialCleanFlow, key)).toBe(false);
    expect(cleanFlowReducer(initialCleanFlow, { type: "start-delete", key }).phase).toBe("idle");
  });

  it("cannot delete while the dry run is running", () => {
    const s = cleanFlowReducer(initialCleanFlow, { type: "start-dry", key, jobId: 5n });
    expect(s.phase).toBe("dry-running");
    expect(canDelete(s, key)).toBe(false);
    expect(cleanFlowReducer(s, { type: "start-delete", key }).phase).toBe("dry-running");
  });

  it("can delete after a successful dry run", () => {
    const s = dryDone();
    expect(s.phase).toBe("dry-done");
    expect(canDelete(s, key)).toBe(true);
    expect(cleanFlowReducer(s, { type: "start-delete", key }).phase).toBe("deleting");
  });

  it("host order does not change the key", () => {
    expect(cleanKey({ path: "{home}/Desktop/x", mode: "contents", hostIds: [1n, 2n] })).toBe(key);
  });

  it("drops the dry run when the parameters change", () => {
    const changed = cleanKey({ path: "{home}/Desktop/y", mode: "contents", hostIds: [1n, 2n] });
    const s = cleanFlowReducer(dryDone(), { type: "edit", key: changed });
    expect(s).toEqual(initialCleanFlow);
    // The old key can not delete either.
    expect(canDelete(dryDone(), changed)).toBe(false);
  });

  it("keeps the dry run for an unchanged form", () => {
    const s = dryDone();
    expect(cleanFlowReducer(s, { type: "edit", key })).toBe(s);
  });

  it("drops the dry run when the host selection changes", () => {
    const k2 = cleanKey({ path: "{home}/Desktop/x", mode: "contents", hostIds: [1n] });
    expect(cleanFlowReducer(dryDone(), { type: "edit", key: k2 })).toEqual(initialCleanFlow);
  });

  it("goes back to idle when the dry run fails or nothing is OK", () => {
    const run = cleanFlowReducer(initialCleanFlow, { type: "start-dry", key, jobId: 5n });
    expect(cleanFlowReducer(run, { type: "settle", jobId: 5n, ok: false, okHostIds: [] })).toEqual(
      initialCleanFlow,
    );
    expect(cleanFlowReducer(run, { type: "settle", jobId: 5n, ok: true, okHostIds: [] })).toEqual(
      initialCleanFlow,
    );
  });

  it("ignores the result of an old dry run", () => {
    const run = cleanFlowReducer(initialCleanFlow, { type: "start-dry", key, jobId: 6n });
    expect(cleanFlowReducer(run, { type: "settle", jobId: 5n, ok: true, okHostIds: [1n] })).toBe(
      run,
    );
  });
});
