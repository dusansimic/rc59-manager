import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { useDebounced } from "./useDebounced";

beforeEach(() => vi.useFakeTimers());
afterEach(() => vi.useRealTimers());

describe("useDebounced", () => {
  it("returns the first value at once", () => {
    const { result } = renderHook(() => useDebounced("a"));
    expect(result.current).toBe("a");
  });

  it("updates only after the delay", () => {
    const { result, rerender } = renderHook(({ v }) => useDebounced(v, 300), {
      initialProps: { v: "a" },
    });
    rerender({ v: "b" });
    act(() => void vi.advanceTimersByTime(299));
    expect(result.current).toBe("a");
    act(() => void vi.advanceTimersByTime(1));
    expect(result.current).toBe("b");
  });

  it("restarts the timer on each change", () => {
    const { result, rerender } = renderHook(({ v }) => useDebounced(v, 100), {
      initialProps: { v: 1 },
    });
    rerender({ v: 2 });
    act(() => void vi.advanceTimersByTime(80));
    rerender({ v: 3 });
    act(() => void vi.advanceTimersByTime(80));
    expect(result.current).toBe(1);
    act(() => void vi.advanceTimersByTime(20));
    expect(result.current).toBe(3);
  });
});
