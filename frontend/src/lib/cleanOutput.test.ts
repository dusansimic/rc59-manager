import { describe, expect, it } from "vitest";
import { parseCleanOutput } from "./cleanOutput";

describe("parseCleanOutput", () => {
  it("separates header, entries and count", () => {
    const r = parseCleanOutput(
      "dry run: contents of /home/s/x\na.txt\nsub/b.txt\nitems in the folder: 120 (first 2 shown)\n",
    );
    expect(r).toEqual({
      header: "dry run: contents of /home/s/x",
      entries: ["a.txt", "sub/b.txt"],
      count: 120,
    });
  });
  it("uses the listed entries when there is no count", () => {
    expect(parseCleanOutput("a\nb\nRCM_PATH=/x\n").count).toBe(2);
    expect(parseCleanOutput("").count).toBe(0);
  });
});
