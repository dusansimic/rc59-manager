import { describe, expect, it } from "vitest";
import {
  invert,
  prune,
  selectAll,
  selectNone,
  selectOnline,
  selectRect,
  toggle,
  toggleCol,
  toggleRow,
  type SelectableHost,
} from "./selection";

const hosts: SelectableHost[] = [
  { id: 1n, enabled: true, online: true, row: 0, col: 0 },
  { id: 2n, enabled: true, online: false, row: 0, col: 1 },
  { id: 3n, enabled: false, online: true, row: 0, col: 2 },
  { id: 4n, enabled: true, online: true, row: 1, col: 0 },
  { id: 5n, enabled: true, online: true, row: 1, col: 1 },
  { id: 6n, enabled: true, online: true },
];
const ids = (s: ReadonlySet<bigint>) => [...s].sort((a, b) => Number(a - b));

describe("selection", () => {
  it("toggles a host", () => {
    const a = toggle(new Set(), 1n);
    expect(ids(a)).toEqual([1n]);
    expect(ids(toggle(a, 1n))).toEqual([]);
  });

  it("never selects disabled hosts", () => {
    expect(ids(selectAll(hosts))).toEqual([1n, 2n, 4n, 5n, 6n]);
    expect(ids(selectOnline(hosts))).toEqual([1n, 4n, 5n, 6n]);
    expect(ids(invert(new Set([1n]), hosts))).toEqual([2n, 4n, 5n, 6n]);
    expect(selectNone().size).toBe(0);
  });

  it("selects a rectangle in any corner order", () => {
    const r = selectRect(new Set(), hosts, { row: 1, col: 1 }, { row: 0, col: 0 });
    expect(ids(r)).toEqual([1n, 2n, 4n, 5n]);
  });

  it("rectangle skips disabled and unplaced hosts, additive keeps old", () => {
    const r = selectRect(new Set([6n]), hosts, { row: 0, col: 0 }, { row: 0, col: 2 }, true);
    expect(ids(r)).toEqual([1n, 2n, 6n]);
    const r2 = selectRect(new Set([6n]), hosts, { row: 0, col: 0 }, { row: 0, col: 2 });
    expect(ids(r2)).toEqual([1n, 2n]);
  });

  it("toggles a row and a column", () => {
    const a = toggleRow(new Set(), hosts, 1);
    expect(ids(a)).toEqual([4n, 5n]);
    expect(ids(toggleRow(a, hosts, 1))).toEqual([]);
    const c = toggleCol(new Set([1n]), hosts, 0);
    expect(ids(c)).toEqual([1n, 4n]);
    expect(ids(toggleCol(c, hosts, 0))).toEqual([]);
  });

  it("prunes unknown and disabled ids", () => {
    expect(ids(prune(new Set([1n, 3n, 99n]), hosts))).toEqual([1n]);
    const same = new Set([1n]);
    expect(prune(same, hosts)).toBe(same);
  });
});
