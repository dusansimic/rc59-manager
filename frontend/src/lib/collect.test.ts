import { describe, expect, it } from "vitest";
import { collectJobFolder, savedPath } from "./collect";

describe("collect path", () => {
  it("reads the saved to line", () => {
    expect(savedPath("skipped x: link\nsaved to /r/TEST/2026-01-01_1000_7/rc101\n")).toBe(
      "/r/TEST/2026-01-01_1000_7/rc101",
    );
    expect(savedPath("nothing")).toBeNull();
  });
  it("returns the parent folder", () => {
    expect(
      collectJobFolder([
        { stdout: "", message: "failed" },
        { stdout: "saved to /r/TEST/s_7/rc102\n", message: "done" },
      ]),
    ).toBe("/r/TEST/s_7");
    expect(collectJobFolder([{ stdout: "", message: "saved to /r/TEST/s_7/rc103" }])).toBe(
      "/r/TEST/s_7",
    );
    expect(collectJobFolder([{ stdout: "", message: "" }])).toBeNull();
  });
});
