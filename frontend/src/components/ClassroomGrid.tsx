import { CheckCircle2, Loader2, MinusCircle, XCircle } from "lucide-react";
import { type MouseEvent, type ReactNode, useEffect, useMemo, useState } from "react";
import { MarkView } from "@/components/MarkView";
import type { MarkKind } from "@/gen/rcm/v1/classrooms_pb";
import type { Cell } from "@/lib/selection";
import { naturalCompare } from "@/lib/layout";
import { cn } from "@/lib/utils";

/** Minimal host shape. The proto Host message fits. */
export interface GridHost {
  id: bigint;
  hostname: string;
  label?: string;
  enabled: boolean;
  gridRow?: number;
  gridCol?: number;
}

export interface GridMark {
  row: number;
  col: number;
  kind: MarkKind;
  text: string;
}

export type OnlineStatus = "online" | "offline" | "unknown";

/** Per host job state, drawn as an overlay on the cell (P5 fills it). */
export interface JobCellState {
  state: "queued" | "running" | "ok" | "failed" | "cancelled";
  /** 0..1, optional progress bar */
  progress?: number;
}

export interface ClassroomGridProps {
  rows: number;
  cols: number;
  hosts: readonly GridHost[];
  marks: readonly GridMark[];
  /** Selected host ids. Cells are highlighted. */
  selected?: ReadonlySet<bigint>;
  /** Online state per host id. Missing = unknown. */
  statusMap?: ReadonlyMap<bigint, OnlineStatus>;
  /** Job state per host id. Shown as an overlay. */
  jobStateMap?: ReadonlyMap<bigint, JobCellState>;
  /** Click on a host cell (also in the unplaced strip). Shift-click is not used for drag, use e.shiftKey if needed. */
  onCellClick?: (host: GridHost, e: MouseEvent) => void;
  /** Shift + drag over cells. a and b are 0-based cells. additive = ctrl/meta held. */
  onRectSelect?: (a: Cell, b: Cell, additive: boolean) => void;
  /** Click on a row / column header (0-based index). Headers are plain text when not set. */
  onRowHeaderClick?: (row: number) => void;
  onColHeaderClick?: (col: number) => void;
  /** Extra content drawn over a host cell (P5 can use it instead of jobStateMap). */
  renderOverlay?: (host: GridHost) => ReactNode;
  /** Show hosts without a grid position in a strip below the grid. Default true. */
  showUnplaced?: boolean;
}

const key = (r: number, c: number) => `${r}:${c}`;

export function ClassroomGrid({
  rows,
  cols,
  hosts,
  marks,
  selected,
  statusMap,
  jobStateMap,
  onCellClick,
  onRectSelect,
  onRowHeaderClick,
  onColHeaderClick,
  renderOverlay,
  showUnplaced = true,
}: ClassroomGridProps) {
  const [drag, setDrag] = useState<{ a: Cell; b: Cell; additive: boolean } | null>(null);

  const { byCell, markByCell, unplaced } = useMemo(() => {
    const byCell = new Map<string, GridHost>();
    const unplaced: GridHost[] = [];
    for (const h of hosts) {
      if (h.gridRow !== undefined && h.gridCol !== undefined)
        byCell.set(key(h.gridRow, h.gridCol), h);
      else unplaced.push(h);
    }
    unplaced.sort((a, b) => naturalCompare(a.hostname, b.hostname));
    const markByCell = new Map(marks.map((m) => [key(m.row, m.col), m]));
    return { byCell, markByCell, unplaced };
  }, [hosts, marks]);

  // Finish a rectangle drag on pointer release anywhere.
  useEffect(() => {
    if (!drag) return;
    const up = () => {
      onRectSelect?.(drag.a, drag.b, drag.additive);
      setDrag(null);
    };
    window.addEventListener("pointerup", up, { once: true });
    return () => window.removeEventListener("pointerup", up);
  }, [drag, onRectSelect]);

  const inDragRect = (r: number, c: number) =>
    drag !== null &&
    r >= Math.min(drag.a.row, drag.b.row) &&
    r <= Math.max(drag.a.row, drag.b.row) &&
    c >= Math.min(drag.a.col, drag.b.col) &&
    c <= Math.max(drag.a.col, drag.b.col);

  const renderHost = (h: GridHost, r?: number, c?: number) => {
    const status = statusMap?.get(h.id) ?? "unknown";
    const job = jobStateMap?.get(h.id);
    const isSel = selected?.has(h.id) ?? false;
    const dragging = r !== undefined && c !== undefined && inDragRect(r, c);
    return (
      <button
        type="button"
        key={h.id.toString()}
        data-host-id={h.id.toString()}
        aria-pressed={isSel}
        onClick={(e) => onCellClick?.(h, e)}
        onPointerDown={(e) => {
          if (e.shiftKey && onRectSelect && r !== undefined && c !== undefined && e.button === 0) {
            e.preventDefault();
            setDrag({
              a: { row: r, col: c },
              b: { row: r, col: c },
              additive: e.ctrlKey || e.metaKey,
            });
          }
        }}
        onPointerEnter={() => {
          if (drag && r !== undefined && c !== undefined)
            setDrag({ ...drag, b: { row: r, col: c } });
        }}
        className={cn(
          "relative flex h-full min-h-12 w-full flex-col items-start justify-center rounded-md border px-1.5 py-1 text-left transition-colors select-none",
          h.enabled ? "bg-card hover:bg-accent" : "bg-muted/40 text-muted-foreground opacity-60",
          status === "online" && h.enabled && "border-emerald-600/60",
          status === "offline" && h.enabled && "border-red-600/40",
          isSel && "border-primary bg-primary/15 ring-2 ring-primary",
          dragging && "bg-primary/25 ring-2 ring-primary/60",
        )}
      >
        <span className="flex w-full items-center gap-1">
          <span
            className={cn(
              "size-1.5 shrink-0 rounded-full",
              status === "online"
                ? "bg-emerald-500"
                : status === "offline"
                  ? "bg-red-500"
                  : "bg-muted-foreground/40",
            )}
          />
          <span className="truncate font-mono text-xs">{h.hostname}</span>
        </span>
        {h.label && (
          <span className="w-full truncate pl-2.5 text-[10px] text-muted-foreground">
            {h.label}
          </span>
        )}
        {job && (
          <span className="absolute top-0.5 right-0.5">
            {job.state === "running" && <Loader2 className="size-3.5 animate-spin text-sky-400" />}
            {job.state === "queued" && <Loader2 className="size-3.5 text-muted-foreground" />}
            {job.state === "ok" && <CheckCircle2 className="size-3.5 text-emerald-400" />}
            {job.state === "failed" && <XCircle className="size-3.5 text-red-400" />}
            {job.state === "cancelled" && (
              <MinusCircle className="size-3.5 text-muted-foreground" />
            )}
          </span>
        )}
        {job?.progress !== undefined && job.state === "running" && (
          <span className="absolute inset-x-1 bottom-0.5 h-0.5 overflow-hidden rounded bg-muted">
            <span
              className="block h-full bg-sky-400"
              style={{ width: `${Math.round(job.progress * 100)}%` }}
            />
          </span>
        )}
        {renderOverlay?.(h)}
      </button>
    );
  };

  const headerCls = "flex items-center justify-center text-[11px] text-muted-foreground";
  const cells: ReactNode[] = [<div key="corner" />];
  for (let c = 0; c < cols; c++) {
    cells.push(
      onColHeaderClick ? (
        <button
          key={`ch${c}`}
          type="button"
          className={cn(headerCls, "rounded hover:bg-accent")}
          onClick={() => onColHeaderClick(c)}
        >
          {c + 1}
        </button>
      ) : (
        <div key={`ch${c}`} className={headerCls}>
          {c + 1}
        </div>
      ),
    );
  }
  for (let r = 0; r < rows; r++) {
    cells.push(
      onRowHeaderClick ? (
        <button
          key={`rh${r}`}
          type="button"
          className={cn(headerCls, "rounded px-1 hover:bg-accent")}
          onClick={() => onRowHeaderClick(r)}
        >
          {r + 1}
        </button>
      ) : (
        <div key={`rh${r}`} className={cn(headerCls, "px-1")}>
          {r + 1}
        </div>
      ),
    );
    for (let c = 0; c < cols; c++) {
      const h = byCell.get(key(r, c));
      const m = markByCell.get(key(r, c));
      cells.push(
        <div key={key(r, c)} className="min-h-12">
          {h ? (
            renderHost(h, r, c)
          ) : m ? (
            <MarkView kind={m.kind} text={m.text} />
          ) : (
            <div className="h-full rounded-md border border-dashed border-border/40" />
          )}
        </div>,
      );
    }
  }

  return (
    <div className="space-y-3">
      <div
        className="grid gap-1"
        style={{ gridTemplateColumns: `1.5rem repeat(${cols}, minmax(5rem, 1fr))` }}
      >
        {cells}
      </div>
      {showUnplaced && unplaced.length > 0 && (
        <div className="space-y-1">
          <div className="text-xs text-muted-foreground">Unplaced hosts ({unplaced.length})</div>
          <div
            className="grid gap-1"
            style={{ gridTemplateColumns: "repeat(auto-fill, minmax(5rem, 1fr))" }}
          >
            {unplaced.map((h) => renderHost(h))}
          </div>
        </div>
      )}
    </div>
  );
}
