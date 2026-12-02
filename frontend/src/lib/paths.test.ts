import { describe, expect, it } from "vitest";
import { baseName, breadcrumbs, joinPath } from "./paths";

describe("paths", () => {
  it("joins", () => {
    expect(joinPath("/", "a")).toBe("/a");
    expect(joinPath("/home/u", "a b")).toBe("/home/u/a b");
    expect(joinPath("/home/u/", "a")).toBe("/home/u/a");
  });
  it("makes breadcrumbs", () => {
    expect(breadcrumbs("/home/u")).toEqual([
      { name: "/", path: "/" },
      { name: "home", path: "/home" },
      { name: "u", path: "/home/u" },
    ]);
    expect(breadcrumbs("/")).toHaveLength(1);
  });
  it("gets the base name", () => {
    expect(baseName("/a/b/")).toBe("b");
    expect(baseName("/")).toBe("/");
  });
});
