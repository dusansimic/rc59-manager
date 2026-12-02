import { create } from "@bufbuild/protobuf";
import { describe, expect, it } from "vitest";
import { HostState, WatchStatusResponseSchema } from "@/gen/rcm/v1/status_pb";
import type { OnlineStatus } from "@/components/ClassroomGrid";
import { applyStatus, countOnline } from "./status";

const msg = (snapshot: boolean, statuses: [bigint, HostState][]) =>
  create(WatchStatusResponseSchema, {
    snapshot,
    statuses: statuses.map(([hostId, state]) => ({ hostId, state })),
  });

describe("applyStatus", () => {
  it("maps host states", () => {
    const m = applyStatus(
      new Map(),
      msg(true, [
        [1n, HostState.ONLINE],
        [2n, HostState.OFFLINE],
        [3n, HostState.UNSPECIFIED],
      ]),
    );
    expect([...m]).toEqual([
      [1n, "online"],
      [2n, "offline"],
      [3n, "unknown"],
    ]);
  });

  it("a snapshot replaces the whole map", () => {
    const prev = new Map<bigint, OnlineStatus>([[9n, "online"]]);
    const m = applyStatus(prev, msg(true, [[1n, HostState.ONLINE]]));
    expect(m.has(9n)).toBe(false);
  });

  it("an update changes single hosts and keeps the rest", () => {
    const prev = new Map<bigint, OnlineStatus>([
      [1n, "online"],
      [2n, "online"],
    ]);
    const m = applyStatus(prev, msg(false, [[2n, HostState.OFFLINE]]));
    expect(m.get(1n)).toBe("online");
    expect(m.get(2n)).toBe("offline");
    expect(prev.get(2n)).toBe("online");
  });
});

describe("countOnline", () => {
  it("counts enabled online hosts only", () => {
    const map = new Map<bigint, OnlineStatus>([
      [1n, "online"],
      [2n, "online"],
      [3n, "offline"],
    ]);
    const hosts = [
      { id: 1n, enabled: true },
      { id: 2n, enabled: false },
      { id: 3n, enabled: true },
      { id: 4n, enabled: true },
    ];
    expect(countOnline(map, hosts)).toBe(1);
  });
});
