import { Code, ConnectError } from "@connectrpc/connect";
import { describe, expect, it, vi } from "vitest";
import { consume } from "./stream";

async function* gen<T>(items: T[], err?: unknown): AsyncGenerator<T> {
  for (const i of items) yield i;
  if (err) throw err;
}

describe("consume", () => {
  it("delivers all messages and returns when the stream ends", async () => {
    const got: number[] = [];
    await consume(
      () => gen([1, 2, 3]),
      (m) => got.push(m),
      new AbortController().signal,
    );
    expect(got).toEqual([1, 2, 3]);
  });

  it("reports an error and stops without retry", async () => {
    const onError = vi.fn();
    const open = vi.fn(() => gen([], new Error("x")));
    await consume(open, () => {}, new AbortController().signal, { onError });
    expect(onError).toHaveBeenCalledTimes(1);
    expect(open).toHaveBeenCalledTimes(1);
  });

  it("opens the stream again with retry", async () => {
    const ac = new AbortController();
    const got: number[] = [];
    let n = 0;
    await consume(
      () => gen([++n]),
      (m) => {
        got.push(m);
        if (m === 3) ac.abort();
      },
      ac.signal,
      { retry: true, delayMs: 1 },
    );
    expect(got).toEqual([1, 2, 3]);
  });

  it("supports retry as a function", async () => {
    let n = 0;
    const open = vi.fn(() => gen([++n]));
    await consume(open, () => {}, new AbortController().signal, {
      retry: () => n < 2,
      delayMs: 1,
    });
    expect(open).toHaveBeenCalledTimes(2);
  });

  it.each([Code.NotFound, Code.Unauthenticated, Code.Unimplemented, Code.PermissionDenied])(
    "does not retry fatal code %s",
    async (code) => {
      const open = vi.fn(() => gen([], new ConnectError("x", code)));
      await consume(open, () => {}, new AbortController().signal, { retry: true, delayMs: 1 });
      expect(open).toHaveBeenCalledTimes(1);
    },
  );

  it("retries a non fatal Connect error", async () => {
    const ac = new AbortController();
    let n = 0;
    const open = vi.fn(() => {
      n++;
      if (n === 2) ac.abort();
      return gen([], new ConnectError("x", Code.Unavailable));
    });
    await consume(open, () => {}, ac.signal, { retry: true, delayMs: 1 });
    expect(open).toHaveBeenCalledTimes(2);
  });

  it("does not report errors after abort", async () => {
    const ac = new AbortController();
    const onError = vi.fn();
    await consume(
      () =>
        (async function* () {
          ac.abort();
          throw new Error("aborted");
          yield 1;
        })(),
      () => {},
      ac.signal,
      { onError, retry: true },
    );
    expect(onError).not.toHaveBeenCalled();
  });

  it("stops the pause when aborted", async () => {
    const ac = new AbortController();
    const p = consume(
      () => gen<number>([]),
      () => {},
      ac.signal,
      { retry: true, delayMs: 60_000 },
    );
    setTimeout(() => ac.abort(), 5);
    await p;
  });

  it("does nothing with an aborted signal", async () => {
    const ac = new AbortController();
    ac.abort();
    const open = vi.fn(() => gen([1]));
    await consume(open, () => {}, ac.signal);
    expect(open).not.toHaveBeenCalled();
  });
});
