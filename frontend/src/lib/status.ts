import { HostState, type WatchStatusResponse } from "@/gen/rcm/v1/status_pb";
import type { OnlineStatus } from "@/components/ClassroomGrid";

/** Apply a WatchStatus message: a snapshot replaces the map, later messages change single hosts. */
export function applyStatus(
  prev: ReadonlyMap<bigint, OnlineStatus>,
  msg: WatchStatusResponse,
): Map<bigint, OnlineStatus> {
  const next = new Map(msg.snapshot ? [] : prev);
  for (const s of msg.statuses) {
    next.set(
      s.hostId,
      s.state === HostState.ONLINE
        ? "online"
        : s.state === HostState.OFFLINE
          ? "offline"
          : "unknown",
    );
  }
  return next;
}

export function countOnline(
  map: ReadonlyMap<bigint, OnlineStatus>,
  hosts: readonly { id: bigint; enabled: boolean }[],
): number {
  return hosts.filter((h) => h.enabled && map.get(h.id) === "online").length;
}
