// Pure layout logic for the layout editor. No React here.
// Grid positions are 0-based. Host ids are bigint (int64 from protobuf).

import { MarkKind } from "@/gen/rcm/v1/classrooms_pb";

export type HostId = bigint;

export const MIN_SIZE = 1;
export const MAX_SIZE = 30;

export interface Pos {
  row: number;
  col: number;
}

export interface LayoutMark extends Pos {
  kind: MarkKind;
  text: string;
}

export interface LayoutDraft {
  rows: number;
  cols: number;
  /** Placed hosts. Hosts that are not here are unplaced. */
  placed: ReadonlyMap<HostId, Pos>;
  marks: readonly LayoutMark[];
}

export interface NamedHost {
  id: HostId;
  hostname: string;
}

const collator = new Intl.Collator("en", { numeric: true, sensitivity: "base" });

/** Natural order: rc2 before rc10. */
export function naturalCompare(a: string, b: string): number {
  return collator.compare(a, b);
}

export function inBounds(d: Pick<LayoutDraft, "rows" | "cols">, p: Pos): boolean {
  return p.row >= 0 && p.col >= 0 && p.row < d.rows && p.col < d.cols;
}

export function hostAt(d: LayoutDraft, row: number, col: number): HostId | undefined {
  for (const [id, p] of d.placed) if (p.row === row && p.col === col) return id;
  return undefined;
}

export function markAt(d: LayoutDraft, row: number, col: number): LayoutMark | undefined {
  return d.marks.find((m) => m.row === row && m.col === col);
}

export function isEmptyCell(d: LayoutDraft, row: number, col: number): boolean {
  return hostAt(d, row, col) === undefined && markAt(d, row, col) === undefined;
}

/** Cell index map "row:col" -> host id, for fast rendering. */
export function cellIndex(d: LayoutDraft): Map<string, HostId> {
  const m = new Map<string, HostId>();
  for (const [id, p] of d.placed) m.set(`${p.row}:${p.col}`, id);
  return m;
}

/**
 * Put a host in a cell.
 * - Empty cell: the host moves there.
 * - Cell with another host: swap. When the dragged host was unplaced,
 *   the other host becomes unplaced.
 * - Cell with a mark, or out of bounds: nothing changes.
 */
export function placeHost(d: LayoutDraft, id: HostId, row: number, col: number): LayoutDraft {
  const target = { row, col };
  if (!inBounds(d, target) || markAt(d, row, col)) return d;
  const other = hostAt(d, row, col);
  if (other === id) return d;
  const from = d.placed.get(id);
  const placed = new Map(d.placed);
  if (other !== undefined) {
    if (from) placed.set(other, from);
    else placed.delete(other);
  }
  placed.set(id, target);
  return { ...d, placed };
}

export function unplaceHost(d: LayoutDraft, id: HostId): LayoutDraft {
  if (!d.placed.has(id)) return d;
  const placed = new Map(d.placed);
  placed.delete(id);
  return { ...d, placed };
}

/** Put a mark on an empty cell. A mark that is already there is replaced. */
export function setMark(d: LayoutDraft, mark: LayoutMark): LayoutDraft {
  if (!inBounds(d, mark) || hostAt(d, mark.row, mark.col) !== undefined) return d;
  const marks = d.marks.filter((m) => !(m.row === mark.row && m.col === mark.col));
  marks.push(mark);
  return { ...d, marks };
}

export function clearMark(d: LayoutDraft, row: number, col: number): LayoutDraft {
  if (!markAt(d, row, col)) return d;
  return { ...d, marks: d.marks.filter((m) => !(m.row === row && m.col === col)) };
}

/** Smallest grid that still holds every placed host. */
export function minSize(d: LayoutDraft): { rows: number; cols: number } {
  let rows = MIN_SIZE;
  let cols = MIN_SIZE;
  for (const p of d.placed.values()) {
    rows = Math.max(rows, p.row + 1);
    cols = Math.max(cols, p.col + 1);
  }
  return { rows, cols };
}

/** True when the new size is in range and holds all placed hosts. */
export function canResize(d: LayoutDraft, rows: number, cols: number): boolean {
  if (!Number.isInteger(rows) || !Number.isInteger(cols)) return false;
  if (rows < MIN_SIZE || cols < MIN_SIZE || rows > MAX_SIZE || cols > MAX_SIZE) return false;
  const min = minSize(d);
  return rows >= min.rows && cols >= min.cols;
}

/** Change the grid size. Blocked (returns the same draft) if a host would fall outside. Marks outside are dropped. */
export function resize(d: LayoutDraft, rows: number, cols: number): LayoutDraft {
  if (!canResize(d, rows, cols)) return d;
  return {
    ...d,
    rows,
    cols,
    marks: d.marks.filter((m) => m.row < rows && m.col < cols),
  };
}

/**
 * Fill empty cells row by row with the unplaced hosts, in natural hostname order.
 * Hosts that do not fit stay unplaced.
 */
export function autoPlace(d: LayoutDraft, hosts: readonly NamedHost[]): LayoutDraft {
  const queue = hosts
    .filter((h) => !d.placed.has(h.id))
    .sort((a, b) => naturalCompare(a.hostname, b.hostname));
  if (queue.length === 0) return d;
  const taken = new Set<string>();
  for (const p of d.placed.values()) taken.add(`${p.row}:${p.col}`);
  for (const m of d.marks) taken.add(`${m.row}:${m.col}`);
  const placed = new Map(d.placed);
  let i = 0;
  for (let r = 0; r < d.rows && i < queue.length; r++) {
    for (let c = 0; c < d.cols && i < queue.length; c++) {
      if (taken.has(`${r}:${c}`)) continue;
      const h = queue[i];
      if (!h) break;
      placed.set(h.id, { row: r, col: c });
      i++;
    }
  }
  return { ...d, placed };
}

export function unplacedHosts<T extends NamedHost>(d: LayoutDraft, hosts: readonly T[]): T[] {
  return hosts
    .filter((h) => !d.placed.has(h.id))
    .sort((a, b) => naturalCompare(a.hostname, b.hostname));
}

/** Stable text form, used to detect unsaved changes. */
export function serialize(d: LayoutDraft): string {
  const placed = [...d.placed].map(([id, p]) => [id.toString(), p.row, p.col] as const);
  placed.sort((a, b) => (a[0] < b[0] ? -1 : a[0] > b[0] ? 1 : 0));
  const marks = [...d.marks]
    .map((m) => [m.row, m.col, m.kind, m.text] as const)
    .sort((a, b) => a[0] - b[0] || a[1] - b[1]);
  return JSON.stringify({ r: d.rows, c: d.cols, placed, marks });
}

export function isDirty(a: LayoutDraft, b: LayoutDraft): boolean {
  return serialize(a) !== serialize(b);
}

export interface LayoutSource {
  gridRows: number;
  gridCols: number;
  hosts: readonly { id: HostId; gridRow?: number; gridCol?: number }[];
  marks: readonly { row: number; col: number; kind: MarkKind; text: string }[];
}

/** Build a draft from a classroom message. */
export function fromClassroom(c: LayoutSource): LayoutDraft {
  const placed = new Map<HostId, Pos>();
  for (const h of c.hosts) {
    if (h.gridRow !== undefined && h.gridCol !== undefined) {
      placed.set(h.id, { row: h.gridRow, col: h.gridCol });
    }
  }
  return {
    rows: c.gridRows,
    cols: c.gridCols,
    placed,
    marks: c.marks.map((m) => ({ row: m.row, col: m.col, kind: m.kind, text: m.text })),
  };
}

/** Positions for SaveLayout. Every host is listed; unplaced hosts have no row/col. */
export function toPositions(
  d: LayoutDraft,
  hostIds: readonly HostId[],
): { hostId: HostId; row?: number; col?: number }[] {
  return hostIds.map((id) => {
    const p = d.placed.get(id);
    return p ? { hostId: id, row: p.row, col: p.col } : { hostId: id };
  });
}

export const markLabels: Record<number, string> = {
  [MarkKind.TEACHER]: "Teacher desk",
  [MarkKind.AISLE]: "Aisle",
  [MarkKind.DOOR]: "Door",
  [MarkKind.LABEL]: "Label",
};
