import { describe, expect, it } from "vitest";
import { MarkKind } from "@/gen/rcm/v1/classrooms_pb";
import {
  autoPlace,
  canResize,
  clearMark,
  fromClassroom,
  hostAt,
  isDirty,
  naturalCompare,
  placeHost,
  resize,
  setMark,
  toPositions,
  unplaceHost,
  unplacedHosts,
  type LayoutDraft,
} from "./layout";

function draft(rows = 3, cols = 3, placed: [bigint, number, number][] = []): LayoutDraft {
  return {
    rows,
    cols,
    placed: new Map(placed.map(([id, row, col]) => [id, { row, col }])),
    marks: [],
  };
}

describe("placeHost", () => {
  it("moves a host to an empty cell", () => {
    const d = placeHost(draft(3, 3, [[1n, 0, 0]]), 1n, 2, 1);
    expect(d.placed.get(1n)).toEqual({ row: 2, col: 1 });
    expect(hostAt(d, 0, 0)).toBeUndefined();
  });

  it("places an unplaced host", () => {
    const d = placeHost(draft(), 1n, 1, 1);
    expect(d.placed.get(1n)).toEqual({ row: 1, col: 1 });
  });

  it("swaps two placed hosts", () => {
    const d = placeHost(
      draft(3, 3, [
        [1n, 0, 0],
        [2n, 1, 1],
      ]),
      1n,
      1,
      1,
    );
    expect(d.placed.get(1n)).toEqual({ row: 1, col: 1 });
    expect(d.placed.get(2n)).toEqual({ row: 0, col: 0 });
  });

  it("unplaces the occupant when an unplaced host lands on it", () => {
    const d = placeHost(draft(3, 3, [[2n, 1, 1]]), 1n, 1, 1);
    expect(d.placed.get(1n)).toEqual({ row: 1, col: 1 });
    expect(d.placed.has(2n)).toBe(false);
  });

  it("ignores marks, out of bounds and same cell", () => {
    const base = setMark(draft(3, 3, [[1n, 0, 0]]), {
      row: 2,
      col: 2,
      kind: MarkKind.DOOR,
      text: "",
    });
    expect(placeHost(base, 1n, 2, 2)).toBe(base);
    expect(placeHost(base, 1n, 3, 0)).toBe(base);
    expect(placeHost(base, 1n, 0, 0)).toBe(base);
  });

  it("does not mutate the input", () => {
    const d = draft(3, 3, [[1n, 0, 0]]);
    placeHost(d, 1n, 1, 1);
    expect(d.placed.get(1n)).toEqual({ row: 0, col: 0 });
  });
});

describe("unplaceHost", () => {
  it("removes a host from the grid", () => {
    const d = unplaceHost(draft(3, 3, [[1n, 0, 0]]), 1n);
    expect(d.placed.size).toBe(0);
  });
  it("is a no-op for an unplaced host", () => {
    const d = draft();
    expect(unplaceHost(d, 5n)).toBe(d);
  });
});

describe("marks", () => {
  it("sets, replaces and clears a mark", () => {
    let d = setMark(draft(), { row: 0, col: 1, kind: MarkKind.AISLE, text: "" });
    d = setMark(d, { row: 0, col: 1, kind: MarkKind.LABEL, text: "Front" });
    expect(d.marks).toHaveLength(1);
    expect(d.marks[0]?.text).toBe("Front");
    d = clearMark(d, 0, 1);
    expect(d.marks).toHaveLength(0);
  });
  it("refuses a mark on a host cell", () => {
    const d = draft(3, 3, [[1n, 0, 0]]);
    expect(setMark(d, { row: 0, col: 0, kind: MarkKind.AISLE, text: "" })).toBe(d);
  });
});

describe("resize", () => {
  const d = draft(5, 5, [[1n, 3, 2]]);
  it("blocks shrinking below placed hosts", () => {
    expect(canResize(d, 3, 5)).toBe(false);
    expect(canResize(d, 5, 2)).toBe(false);
    expect(resize(d, 3, 5)).toBe(d);
  });
  it("allows shrinking to the host bound and growing", () => {
    expect(canResize(d, 4, 3)).toBe(true);
    expect(resize(d, 30, 30).rows).toBe(30);
  });
  it("rejects out of range and non integer", () => {
    expect(canResize(d, 31, 5)).toBe(false);
    expect(canResize(d, 0, 5)).toBe(false);
    expect(canResize(d, 4.5, 5)).toBe(false);
  });
  it("drops marks outside the new grid", () => {
    const m = setMark(draft(5, 5), { row: 4, col: 4, kind: MarkKind.DOOR, text: "" });
    expect(resize(m, 3, 3).marks).toHaveLength(0);
  });
});

describe("autoPlace", () => {
  const hosts = [
    { id: 1n, hostname: "rc10" },
    { id: 2n, hostname: "rc2" },
    { id: 3n, hostname: "rc1" },
  ];
  it("sorts naturally", () => {
    expect(naturalCompare("rc2", "rc10")).toBeLessThan(0);
  });
  it("fills row by row, skipping taken cells", () => {
    let d = draft(2, 2, [[9n, 0, 0]]);
    d = setMark(d, { row: 0, col: 1, kind: MarkKind.AISLE, text: "" });
    const r = autoPlace(d, [...hosts, { id: 9n, hostname: "x" }]);
    expect(r.placed.get(3n)).toEqual({ row: 1, col: 0 });
    expect(r.placed.get(2n)).toEqual({ row: 1, col: 1 });
    expect(r.placed.has(1n)).toBe(false);
    expect(r.placed.get(9n)).toEqual({ row: 0, col: 0 });
  });
  it("lists unplaced hosts in natural order", () => {
    const d = autoPlace(draft(1, 1), hosts);
    expect(unplacedHosts(d, hosts).map((h) => h.hostname)).toEqual(["rc2", "rc10"]);
  });
});

describe("serialization", () => {
  it("detects changes and ignores map order", () => {
    const a = draft(3, 3, [
      [1n, 0, 0],
      [2n, 1, 1],
    ]);
    const b = draft(3, 3, [
      [2n, 1, 1],
      [1n, 0, 0],
    ]);
    expect(isDirty(a, b)).toBe(false);
    expect(isDirty(a, placeHost(a, 1n, 2, 2))).toBe(true);
  });
  it("round trips from a classroom and lists all hosts", () => {
    const d = fromClassroom({
      gridRows: 2,
      gridCols: 2,
      hosts: [{ id: 1n, gridRow: 1, gridCol: 0 }, { id: 2n }],
      marks: [{ row: 0, col: 0, kind: MarkKind.TEACHER, text: "" }],
    });
    expect(toPositions(d, [1n, 2n])).toEqual([{ hostId: 1n, row: 1, col: 0 }, { hostId: 2n }]);
    expect(d.marks).toHaveLength(1);
  });
});
