import { describe, expect, it } from "vitest";
import type { HostRun } from "@/lib/jobState";
import { durationText, formatBytes } from "./HostOutput";

describe("formatBytes", () => {
  it.each([
    [0, "0 B"],
    [1023, "1023 B"],
    [1024, "1.0 KB"],
    [1536n, "1.5 KB"],
    [5 * 1024 * 1024, "5.0 MB"],
    [3 * 1024 ** 3, "3.00 GB"],
  ])("%s -> %s", (n, text) => expect(formatBytes(n)).toBe(text));
});

describe("durationText", () => {
  const at = (ms: number) => new Date(1_700_000_000_000 + ms);
  const run = (started?: Date, finished?: Date) =>
    ({ startedAt: started, finishedAt: finished }) as HostRun;
  it("is empty without both times", () => {
    expect(durationText(run(at(0)))).toBe("");
    expect(durationText(run(undefined, at(0)))).toBe("");
  });
  it("shows a decimal below 10 seconds", () => {
    expect(durationText(run(at(0), at(2500)))).toBe("2.5 s");
  });
  it("rounds from 10 seconds", () => {
    expect(durationText(run(at(0), at(12_400)))).toBe("12 s");
  });
});
