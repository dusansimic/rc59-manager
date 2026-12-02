// Command history for the Run tab (kept in localStorage).

export const HISTORY_KEY = "rcm-command-history";
export const HISTORY_MAX = 20;

/** Put a command at the front. Empty commands are ignored, duplicates move to the front. */
export function pushHistory(list: readonly string[], cmd: string, max = HISTORY_MAX): string[] {
  const c = cmd.trim();
  if (!c) return [...list];
  return [c, ...list.filter((x) => x !== c)].slice(0, max);
}

type Store = Pick<Storage, "getItem" | "setItem">;

function defaultStore(): Store | undefined {
  try {
    return globalThis.localStorage;
  } catch {
    return undefined;
  }
}

export function loadHistory(
  store: Store | undefined = defaultStore(),
  key = HISTORY_KEY,
): string[] {
  try {
    const raw = store?.getItem(key);
    if (!raw) return [];
    const v: unknown = JSON.parse(raw);
    if (!Array.isArray(v)) return [];
    return v.filter((x): x is string => typeof x === "string").slice(0, HISTORY_MAX);
  } catch {
    return [];
  }
}

export function saveHistory(
  list: readonly string[],
  store: Store | undefined = defaultStore(),
  key = HISTORY_KEY,
) {
  try {
    store?.setItem(key, JSON.stringify(list.slice(0, HISTORY_MAX)));
  } catch {
    // Storage can be blocked. The history is only a convenience.
  }
}
