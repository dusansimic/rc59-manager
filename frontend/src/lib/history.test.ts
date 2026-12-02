import { describe, expect, it } from "vitest";
import { HISTORY_MAX, loadHistory, pushHistory, saveHistory } from "./history";

function memStore(initial?: string) {
  let v = initial ?? null;
  return {
    getItem: () => v,
    setItem: (_k: string, x: string) => {
      v = x;
    },
  };
}

describe("pushHistory", () => {
  it("puts the newest command first", () => {
    expect(pushHistory(["a", "b"], "c")).toEqual(["c", "a", "b"]);
  });
  it("moves duplicates to the front", () => {
    expect(pushHistory(["a", "b", "c"], "c")).toEqual(["c", "a", "b"]);
  });
  it("ignores empty commands and trims", () => {
    expect(pushHistory(["a"], "   ")).toEqual(["a"]);
    expect(pushHistory(["a"], "  ls  ")).toEqual(["ls", "a"]);
  });
  it("keeps at most 20 commands", () => {
    let l: string[] = [];
    for (let i = 0; i < 30; i++) l = pushHistory(l, `cmd ${i}`);
    expect(l).toHaveLength(HISTORY_MAX);
    expect(l[0]).toBe("cmd 29");
  });
});

describe("load and save", () => {
  it("round-trips", () => {
    const s = memStore();
    saveHistory(["x", "y"], s);
    expect(loadHistory(s)).toEqual(["x", "y"]);
  });
  it("survives bad data", () => {
    expect(loadHistory(memStore("not json"))).toEqual([]);
    expect(loadHistory(memStore('{"a":1}'))).toEqual([]);
    expect(loadHistory(memStore('["a",1,"b"]'))).toEqual(["a", "b"]);
    expect(loadHistory(undefined)).toEqual([]);
  });
});
