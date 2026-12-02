import { useEffect, useState } from "react";
import type { OnlineStatus } from "@/components/ClassroomGrid";
import { statusClient } from "@/lib/clients";
import { applyStatus } from "@/lib/status";
import { consume } from "@/lib/stream";

const EMPTY: ReadonlyMap<bigint, OnlineStatus> = new Map();

/** Live online status of the hosts of a classroom (WatchStatus stream, reconnects on errors). */
export function useStatusWatch(classroomId: bigint | undefined): ReadonlyMap<bigint, OnlineStatus> {
  const [state, setState] = useState<{ id: bigint; map: Map<bigint, OnlineStatus> } | null>(null);
  useEffect(() => {
    if (classroomId === undefined) return;
    const ac = new AbortController();
    void consume(
      (signal) => statusClient.watchStatus({ classroomId }, { signal }),
      (m) =>
        setState((s) => ({
          id: classroomId,
          map: applyStatus(s?.id === classroomId ? s.map : EMPTY, m),
        })),
      ac.signal,
      { retry: true, delayMs: 3000 },
    );
    return () => ac.abort();
  }, [classroomId]);
  return state && state.id === classroomId ? state.map : EMPTY;
}
