// Pure helpers for host selection (used by the classroom view store).
// Host ids are int64 values from protobuf, so they are bigint.

export type HostId = bigint;
export type Selection = ReadonlySet<HostId>;

export interface SelectableHost {
  id: HostId;
  enabled: boolean;
  online?: boolean;
  /** 0-based grid position. Not set = unplaced. */
  row?: number;
  col?: number;
}

export const emptySelection: Selection = new Set();

export function toggle(sel: Selection, id: HostId): Selection {
  const next = new Set(sel);
  if (next.has(id)) next.delete(id);
  else next.add(id);
  return next;
}

/** Select all enabled hosts. */
export function selectAll(hosts: readonly SelectableHost[]): Selection {
  return new Set(hosts.filter((h) => h.enabled).map((h) => h.id));
}

export function selectNone(): Selection {
  return new Set();
}

/** Invert the selection. Disabled hosts are never selected. */
export function invert(sel: Selection, hosts: readonly SelectableHost[]): Selection {
  return new Set(hosts.filter((h) => h.enabled && !sel.has(h.id)).map((h) => h.id));
}

/** Select enabled hosts that are online. */
export function selectOnline(hosts: readonly SelectableHost[]): Selection {
  return new Set(hosts.filter((h) => h.enabled && h.online).map((h) => h.id));
}

export interface Cell {
  row: number;
  col: number;
}

/**
 * Select enabled hosts inside the rectangle between two cells (inclusive).
 * additive = true keeps the old selection.
 */
export function selectRect(
  sel: Selection,
  hosts: readonly SelectableHost[],
  a: Cell,
  b: Cell,
  additive = false,
): Selection {
  const r0 = Math.min(a.row, b.row);
  const r1 = Math.max(a.row, b.row);
  const c0 = Math.min(a.col, b.col);
  const c1 = Math.max(a.col, b.col);
  const next = new Set(additive ? sel : []);
  for (const h of hosts) {
    if (!h.enabled || h.row === undefined || h.col === undefined) continue;
    if (h.row >= r0 && h.row <= r1 && h.col >= c0 && h.col <= c1) next.add(h.id);
  }
  return next;
}

function toggleLine(
  sel: Selection,
  hosts: readonly SelectableHost[],
  inLine: (h: SelectableHost) => boolean,
): Selection {
  const line = hosts.filter((h) => h.enabled && inLine(h));
  if (line.length === 0) return sel;
  const next = new Set(sel);
  if (line.every((h) => sel.has(h.id))) line.forEach((h) => next.delete(h.id));
  else line.forEach((h) => next.add(h.id));
  return next;
}

/** Select a whole row. When all enabled hosts of the row are selected, deselect them. */
export function toggleRow(
  sel: Selection,
  hosts: readonly SelectableHost[],
  row: number,
): Selection {
  return toggleLine(sel, hosts, (h) => h.row === row);
}

export function toggleCol(
  sel: Selection,
  hosts: readonly SelectableHost[],
  col: number,
): Selection {
  return toggleLine(sel, hosts, (h) => h.col === col);
}

/** Drop ids that no longer exist or are disabled. */
export function prune(sel: Selection, hosts: readonly SelectableHost[]): Selection {
  const ok = new Set(hosts.filter((h) => h.enabled).map((h) => h.id));
  let changed = false;
  const next = new Set<HostId>();
  for (const id of sel) {
    if (ok.has(id)) next.add(id);
    else changed = true;
  }
  return changed ? next : sel;
}
