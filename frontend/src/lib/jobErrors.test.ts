import { describe, expect, it } from "vitest";
import { describeError, isPasswordError } from "./jobErrors";

const codes = [
  "UNREACHABLE",
  "AUTH_FAILED",
  "HOST_KEY_CHANGED",
  "SUDO_BAD_PASSWORD",
  "SUDO_DENIED",
  "TARGET_USER_MISSING",
  "SCP_MISSING",
  "UNSAFE_PATH",
  "TOO_LARGE",
  "CONFLICT",
  "NOT_A_FOLDER",
  "TIMEOUT",
  "CANCELLED",
  "REMOTE_ERROR",
];

describe("describeError", () => {
  it("has a text for every backend code", () => {
    for (const c of codes) {
      const i = describeError(c);
      expect(i.label).not.toBe(c);
      expect(i.hint.length).toBeGreaterThan(5);
    }
  });
  it("uses colors by severity", () => {
    expect(describeError("HOST_KEY_CHANGED").tone).toBe("amber");
    expect(describeError("CANCELLED").tone).toBe("gray");
    expect(describeError("AUTH_FAILED").tone).toBe("red");
  });
  it("shows unknown codes as they are", () => {
    expect(describeError("WEIRD").label).toBe("WEIRD");
    expect(describeError("").label).toBe("Error");
  });
});

describe("isPasswordError", () => {
  it("is true only for the two password codes", () => {
    expect(isPasswordError("AUTH_FAILED")).toBe(true);
    expect(isPasswordError("SUDO_BAD_PASSWORD")).toBe(true);
    expect(isPasswordError("SUDO_DENIED")).toBe(false);
    expect(isPasswordError("")).toBe(false);
  });
});
