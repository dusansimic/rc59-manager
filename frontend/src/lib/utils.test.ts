import { describe, expect, it } from "vitest";
import { cn } from "./utils";

describe("cn", () => {
  const flag = Math.random() > 2;
  it("joins class names and drops falsy values", () => {
    expect(cn("a", flag && "b", undefined, "c")).toBe("a c");
  });
  it("lets the later Tailwind class win", () => {
    expect(cn("p-2", "p-4")).toBe("p-4");
  });
});
