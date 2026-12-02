import { create } from "@bufbuild/protobuf";
import { act, renderHook, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { HostState, WatchStatusResponseSchema } from "@/gen/rcm/v1/status_pb";

const watchStatus = vi.hoisted(() => vi.fn());
vi.mock("@/lib/clients", () => ({ statusClient: { watchStatus } }));

import { useStatusWatch } from "./useStatusWatch";

const m = (snapshot: boolean, hostId: bigint, state: HostState) =>
  create(WatchStatusResponseSchema, { snapshot, statuses: [{ hostId, state }] });

describe("useStatusWatch", () => {
  it("returns an empty map without a classroom", () => {
    const { result } = renderHook(() => useStatusWatch(undefined));
    expect(result.current.size).toBe(0);
    expect(watchStatus).not.toHaveBeenCalled();
  });

  it("applies snapshot and updates, and aborts on unmount", async () => {
    let release!: () => void;
    let signal!: AbortSignal;
    watchStatus.mockImplementation((_req: unknown, opts: { signal: AbortSignal }) => {
      signal = opts.signal;
      return (async function* () {
        yield m(true, 1n, HostState.ONLINE);
        yield m(false, 2n, HostState.OFFLINE);
        await new Promise<void>((r) => (release = r));
      })();
    });
    const { result, unmount } = renderHook(() => useStatusWatch(7n));
    await waitFor(() => expect(result.current.size).toBe(2));
    expect(result.current.get(1n)).toBe("online");
    expect(result.current.get(2n)).toBe("offline");
    expect(watchStatus.mock.calls[0]?.[0]).toEqual({ classroomId: 7n });
    unmount();
    expect(signal.aborted).toBe(true);
    await act(async () => release());
  });
});
