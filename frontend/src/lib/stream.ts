import { Code, ConnectError } from "@connectrpc/connect";

const FATAL = new Set([
  Code.NotFound,
  Code.Unauthenticated,
  Code.Unimplemented,
  Code.PermissionDenied,
]);

const sleep = (ms: number, signal: AbortSignal) =>
  new Promise<void>((resolve) => {
    const t = setTimeout(resolve, ms);
    signal.addEventListener(
      "abort",
      () => {
        clearTimeout(t);
        resolve();
      },
      { once: true },
    );
  });

/**
 * Read a server stream until it ends or the signal aborts.
 * With retry = true a broken or ended stream is opened again after a pause
 * (the server sends a new snapshot first). Fatal errors stop the loop.
 */
export async function consume<T>(
  open: (signal: AbortSignal) => AsyncIterable<T>,
  onMessage: (m: T) => void,
  signal: AbortSignal,
  opts: {
    retry?: boolean | (() => boolean);
    delayMs?: number;
    onError?: (e: unknown) => void;
  } = {},
): Promise<void> {
  const shouldRetry = () => (typeof opts.retry === "function" ? opts.retry() : !!opts.retry);
  while (!signal.aborted) {
    try {
      for await (const m of open(signal)) {
        if (signal.aborted) return;
        onMessage(m);
      }
      if (!shouldRetry()) return;
    } catch (e) {
      if (signal.aborted) return;
      opts.onError?.(e);
      if (!shouldRetry()) return;
      if (e instanceof ConnectError && FATAL.has(e.code)) return;
    }
    await sleep(opts.delayMs ?? 2000, signal);
  }
}
