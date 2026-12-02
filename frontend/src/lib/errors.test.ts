import { Code, ConnectError } from "@connectrpc/connect";
import { toast } from "sonner";
import { afterEach, describe, expect, it, vi } from "vitest";
import { errorMessage, isLockedError, toastError } from "./errors";

vi.mock("sonner", () => ({ toast: { error: vi.fn() } }));

afterEach(() => vi.clearAllMocks());

describe("errorMessage", () => {
  it("explains Unavailable", () => {
    expect(errorMessage(new ConnectError("x", Code.Unavailable))).toBe("Backend is not reachable.");
  });
  it("explains Unauthenticated", () => {
    expect(errorMessage(new ConnectError("x", Code.Unauthenticated))).toMatch(/Session expired/);
  });
  it("uses the raw message of other Connect errors", () => {
    expect(errorMessage(new ConnectError("bad name", Code.InvalidArgument))).toBe("bad name");
  });
  it("uses the message of normal errors", () => {
    expect(errorMessage(new Error("boom"))).toBe("boom");
  });
  it("converts other values to text", () => {
    expect(errorMessage("text")).toBe("text");
    expect(errorMessage(42)).toBe("42");
  });
});

describe("isLockedError", () => {
  it("is true for FailedPrecondition with LOCKED prefix", () => {
    expect(isLockedError(new ConnectError("LOCKED: account 1", Code.FailedPrecondition))).toBe(
      true,
    );
  });
  it("is false for another code or message", () => {
    expect(isLockedError(new ConnectError("LOCKED", Code.Internal))).toBe(false);
    expect(isLockedError(new ConnectError("other", Code.FailedPrecondition))).toBe(false);
    expect(isLockedError(new Error("LOCKED"))).toBe(false);
  });
});

describe("toastError", () => {
  it("shows the message", () => {
    toastError(new Error("boom"));
    expect(toast.error).toHaveBeenCalledWith("boom");
  });
  it("adds a title", () => {
    toastError(new Error("boom"), "Save failed");
    expect(toast.error).toHaveBeenCalledWith("Save failed: boom");
  });
});
