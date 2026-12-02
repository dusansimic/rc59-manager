import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { useNow } from "./useNow";

beforeEach(() => {
  vi.useFakeTimers();
  vi.setSystemTime(new Date("2026-01-01T00:00:00Z"));
});
afterEach(() => vi.useRealTimers());

describe("useNow", () => {
  it("starts with the current time", () => {
    const { result } = renderHook(() => useNow());
    expect(result.current).toBe(Date.now());
  });

  it("refreshes on the interval", () => {
    const { result } = renderHook(() => useNow(1000));
    const start = result.current;
    act(() => void vi.advanceTimersByTime(1000));
    expect(result.current).toBe(start + 1000);
    act(() => void vi.advanceTimersByTime(2000));
    expect(result.current).toBe(start + 3000);
  });

  it("stops the timer on unmount", () => {
    const { unmount } = renderHook(() => useNow(1000));
    expect(vi.getTimerCount()).toBe(1);
    unmount();
    expect(vi.getTimerCount()).toBe(0);
  });
});
