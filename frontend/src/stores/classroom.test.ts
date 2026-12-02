import { beforeEach, describe, expect, it } from "vitest";
import { useClassroomStore } from "./classroom";

beforeEach(() => {
  localStorage.clear();
  useClassroomStore.setState({ lastClassroomId: null, selection: {} });
});

describe("useClassroomStore", () => {
  it("sets and clears the last classroom", () => {
    useClassroomStore.getState().setLastClassroomId("3");
    expect(useClassroomStore.getState().lastClassroomId).toBe("3");
    useClassroomStore.getState().setLastClassroomId(null);
    expect(useClassroomStore.getState().lastClassroomId).toBeNull();
  });

  it("keeps a selection per classroom", () => {
    const a = new Set([1n, 2n]);
    const b = new Set([5n]);
    useClassroomStore.getState().setSelection("1", a);
    useClassroomStore.getState().setSelection("2", b);
    expect(useClassroomStore.getState().selection).toEqual({ "1": a, "2": b });
    useClassroomStore.getState().setSelection("1", new Set());
    expect(useClassroomStore.getState().selection["1"]?.size).toBe(0);
    expect(useClassroomStore.getState().selection["2"]).toBe(b);
  });

  it("persists only the last classroom", () => {
    useClassroomStore.getState().setLastClassroomId("9");
    useClassroomStore.getState().setSelection("9", new Set([1n]));
    const stored = JSON.parse(localStorage.getItem("rcm-classroom") ?? "{}");
    expect(stored.state).toEqual({ lastClassroomId: "9" });
  });
});
