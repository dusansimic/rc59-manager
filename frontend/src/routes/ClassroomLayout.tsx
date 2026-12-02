import { useMutation } from "@connectrpc/connect-query";
import { DragDropProvider, useDraggable, useDroppable } from "@dnd-kit/react";
import { Save, Undo2, Wand2 } from "lucide-react";
import { type ReactNode, useEffect, useState } from "react";
import { useBlocker } from "react-router";
import { toast } from "sonner";
import { ClassroomHeader } from "@/components/ClassroomHeader";
import { ClassroomPage } from "@/components/ClassroomPage";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { MarkView } from "@/components/MarkView";
import { Button } from "@/components/ui/button";
import {
  ContextMenu,
  ContextMenuContent,
  ContextMenuItem,
  ContextMenuSeparator,
  ContextMenuTrigger,
} from "@/components/ui/context-menu";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { type Classroom, ClassroomService, type Host, MarkKind } from "@/gen/rcm/v1/classrooms_pb";
import { useInvalidateAll } from "@/hooks/useInvalidate";
import { toastError } from "@/lib/errors";
import {
  autoPlace,
  canResize,
  clearMark,
  fromClassroom,
  hostAt,
  isDirty,
  type LayoutDraft,
  markAt,
  markLabels,
  minSize,
  placeHost,
  resize,
  serialize,
  setMark,
  toPositions,
  unplaceHost,
  unplacedHosts,
} from "@/lib/layout";
import { cn } from "@/lib/utils";

export function ClassroomLayout() {
  return (
    <ClassroomPage>
      {(c) => (
        // Re-create the editor when the saved layout or the host list changes on the server.
        <Editor
          key={`${c.id}:${serialize(fromClassroom(c))}:${c.hosts.map((h) => h.id).join(",")}`}
          classroom={c}
        />
      )}
    </ClassroomPage>
  );
}

function Editor({ classroom }: { classroom: Classroom }) {
  const invalidate = useInvalidateAll();
  const [base, setBase] = useState<LayoutDraft>(() => fromClassroom(classroom));
  const [draft, setDraft] = useState<LayoutDraft>(base);
  const [labelDlg, setLabelDlg] = useState<{ row: number; col: number; text: string } | null>(null);
  const dirty = isDirty(base, draft);
  const hostById = new Map(classroom.hosts.map((h) => [h.id, h]));

  const save = useMutation(ClassroomService.method.saveLayout, {
    onSuccess: async () => {
      setBase(draft);
      toast.success("Layout saved");
      await invalidate();
    },
    onError: (e) => toastError(e, "Save failed"),
  });

  // Warn on route leave and on tab close / reload.
  const blocker = useBlocker(dirty);
  useEffect(() => {
    if (!dirty) return;
    const h = (e: BeforeUnloadEvent) => e.preventDefault();
    window.addEventListener("beforeunload", h);
    return () => window.removeEventListener("beforeunload", h);
  }, [dirty]);

  const min = minSize(draft);
  const unplaced = unplacedHosts(draft, classroom.hosts);

  return (
    <div className="space-y-4">
      <ClassroomHeader classroom={classroom} />
      <div className="flex flex-wrap items-end gap-3">
        <SizeInput
          label="Rows"
          value={draft.rows}
          min={min.rows}
          onChange={(n) => setDraft((d) => resize(d, n, d.cols))}
          draft={draft}
          dim="rows"
        />
        <SizeInput
          label="Columns"
          value={draft.cols}
          min={min.cols}
          onChange={(n) => setDraft((d) => resize(d, d.rows, n))}
          draft={draft}
          dim="cols"
        />
        <Button
          size="sm"
          variant="outline"
          onClick={() => setDraft((d) => autoPlace(d, classroom.hosts))}
          disabled={unplaced.length === 0}
        >
          <Wand2 /> Auto place
        </Button>
        <div className="ml-auto flex items-center gap-2">
          {dirty && <span className="text-xs text-amber-400">Unsaved changes</span>}
          <Button size="sm" variant="outline" disabled={!dirty} onClick={() => setDraft(base)}>
            <Undo2 /> Discard
          </Button>
          <Button
            size="sm"
            disabled={!dirty || save.isPending}
            onClick={() =>
              save.mutate({
                classroomId: classroom.id,
                rows: draft.rows,
                cols: draft.cols,
                positions: toPositions(
                  draft,
                  classroom.hosts.map((h) => h.id),
                ),
                marks: draft.marks.map((m) => ({
                  row: m.row,
                  col: m.col,
                  kind: m.kind,
                  text: m.text,
                })),
              })
            }
          >
            <Save /> Save
          </Button>
        </div>
      </div>
      <p className="text-xs text-muted-foreground">
        Drag hosts to cells. Drop on a host to swap, drop on the tray to unplace. Keyboard: focus a
        host, press Space, move with arrows, press Space to drop. Right-click an empty cell for
        desk, aisle, door or label.
      </p>

      <DragDropProvider
        onDragEnd={(event) => {
          if (event.canceled) return;
          const { source, target } = event.operation;
          const hostId = source?.data?.hostId as bigint | undefined;
          if (hostId === undefined || !target) return;
          const t = target.data as { kind: "cell"; row: number; col: number } | { kind: "tray" };
          setDraft((d) =>
            t.kind === "tray" ? unplaceHost(d, hostId) : placeHost(d, hostId, t.row, t.col),
          );
        }}
      >
        <div className="flex items-start gap-4">
          <Tray hosts={unplaced} />
          <div className="min-w-0 flex-1 overflow-auto">
            <div
              className="grid gap-1"
              style={{ gridTemplateColumns: `1.5rem repeat(${draft.cols}, minmax(5rem, 1fr))` }}
            >
              <div />
              {Array.from({ length: draft.cols }, (_, c) => (
                <div key={`c${c}`} className="text-center text-[11px] text-muted-foreground">
                  {c + 1}
                </div>
              ))}
              {Array.from({ length: draft.rows }, (_, r) => (
                <Row
                  key={r}
                  r={r}
                  draft={draft}
                  hostById={hostById}
                  setDraft={setDraft}
                  askLabel={setLabelDlg}
                />
              ))}
            </div>
          </div>
        </div>
      </DragDropProvider>

      <Dialog open={labelDlg !== null} onOpenChange={(o) => !o && setLabelDlg(null)}>
        <DialogContent>
          <form
            className="grid gap-3"
            onSubmit={(e) => {
              e.preventDefault();
              if (labelDlg && labelDlg.text.trim()) {
                setDraft((d) =>
                  setMark(d, {
                    row: labelDlg.row,
                    col: labelDlg.col,
                    kind: MarkKind.LABEL,
                    text: labelDlg.text.trim(),
                  }),
                );
              }
              setLabelDlg(null);
            }}
          >
            <DialogHeader>
              <DialogTitle>Label text</DialogTitle>
            </DialogHeader>
            <Label htmlFor="lbl-text" className="sr-only">
              Text
            </Label>
            <Input
              id="lbl-text"
              autoFocus
              value={labelDlg?.text ?? ""}
              onChange={(e) => setLabelDlg((l) => (l ? { ...l, text: e.target.value } : l))}
            />
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setLabelDlg(null)}>
                Cancel
              </Button>
              <Button type="submit">Set</Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        open={blocker.state === "blocked"}
        onOpenChange={(o) => !o && blocker.state === "blocked" && blocker.reset()}
        title="Leave without saving?"
        description="The layout has unsaved changes. They are lost if you leave."
        confirmLabel="Leave"
        onConfirm={() => blocker.state === "blocked" && blocker.proceed()}
      />
    </div>
  );
}

function SizeInput({
  label,
  value,
  min,
  onChange,
  draft,
  dim,
}: {
  label: string;
  value: number;
  min: number;
  onChange: (n: number) => void;
  draft: LayoutDraft;
  dim: "rows" | "cols";
}) {
  const [text, setText] = useState<string | null>(null);
  const shown = text ?? String(value);
  const n = Number(shown);
  const ok = dim === "rows" ? canResize(draft, n, draft.cols) : canResize(draft, draft.rows, n);
  return (
    <div className="grid gap-1">
      <Label htmlFor={`size-${dim}`}>{label}</Label>
      <Input
        id={`size-${dim}`}
        type="number"
        className={cn("w-20", !ok && "border-destructive")}
        min={min}
        max={30}
        value={shown}
        onChange={(e) => {
          setText(e.target.value);
          const v = Number(e.target.value);
          if (
            e.target.value !== "" &&
            (dim === "rows" ? canResize(draft, v, draft.cols) : canResize(draft, draft.rows, v))
          )
            onChange(v);
        }}
        onBlur={() => setText(null)}
        title={ok ? undefined : `1 to 30, at least ${min} (placed hosts)`}
      />
    </div>
  );
}

function HostChip({ host }: { host: Host }) {
  const { ref, isDragging } = useDraggable({ id: `host:${host.id}`, data: { hostId: host.id } });
  return (
    <div
      ref={ref}
      className={cn(
        "flex h-full min-h-12 w-full cursor-grab flex-col justify-center rounded-md border bg-card px-1.5 py-1 text-xs select-none active:cursor-grabbing",
        !host.enabled && "opacity-50",
        isDragging && "opacity-60 ring-2 ring-primary",
      )}
    >
      <span className="truncate font-mono">{host.hostname}</span>
      {host.label && (
        <span className="truncate text-[10px] text-muted-foreground">{host.label}</span>
      )}
    </div>
  );
}

function Tray({ hosts }: { hosts: Host[] }) {
  const { ref, isDropTarget } = useDroppable({ id: "tray", data: { kind: "tray" } });
  return (
    <div
      ref={ref}
      className={cn(
        "w-44 shrink-0 rounded-lg border p-2",
        isDropTarget && "border-primary bg-primary/10",
      )}
    >
      <div className="mb-2 text-xs text-muted-foreground">Unplaced ({hosts.length})</div>
      <div className="grid max-h-[60vh] gap-1 overflow-auto">
        {hosts.map((h) => (
          <div key={h.id.toString()} className="h-12">
            <HostChip host={h} />
          </div>
        ))}
        {hosts.length === 0 && (
          <div className="py-4 text-center text-xs text-muted-foreground">Drop here to unplace</div>
        )}
      </div>
    </div>
  );
}

function Row({
  r,
  draft,
  hostById,
  setDraft,
  askLabel,
}: {
  r: number;
  draft: LayoutDraft;
  hostById: Map<bigint, Host>;
  setDraft: (f: (d: LayoutDraft) => LayoutDraft) => void;
  askLabel: (v: { row: number; col: number; text: string }) => void;
}): ReactNode {
  return (
    <>
      <div className="flex items-center justify-center text-[11px] text-muted-foreground">
        {r + 1}
      </div>
      {Array.from({ length: draft.cols }, (_, c) => (
        <GridCell
          key={c}
          row={r}
          col={c}
          draft={draft}
          hostById={hostById}
          setDraft={setDraft}
          askLabel={askLabel}
        />
      ))}
    </>
  );
}

function GridCell({
  row,
  col,
  draft,
  hostById,
  setDraft,
  askLabel,
}: {
  row: number;
  col: number;
  draft: LayoutDraft;
  hostById: Map<bigint, Host>;
  setDraft: (f: (d: LayoutDraft) => LayoutDraft) => void;
  askLabel: (v: { row: number; col: number; text: string }) => void;
}) {
  const hostId = hostAt(draft, row, col);
  const host = hostId !== undefined ? hostById.get(hostId) : undefined;
  const mark = markAt(draft, row, col);
  const { ref, isDropTarget } = useDroppable({
    id: `cell:${row}:${col}`,
    data: { kind: "cell", row, col },
    disabled: mark !== undefined,
  });
  const mk = (kind: MarkKind) => setDraft((d) => setMark(d, { row, col, kind, text: "" }));

  return (
    <ContextMenu>
      <ContextMenuTrigger asChild>
        <div
          ref={ref}
          tabIndex={host ? undefined : 0}
          className={cn("min-h-12 rounded-md", isDropTarget && "ring-2 ring-primary")}
          aria-label={`Row ${row + 1}, column ${col + 1}`}
        >
          {host ? (
            <HostChip host={host} />
          ) : mark ? (
            <MarkView kind={mark.kind} text={mark.text} />
          ) : (
            <div className="h-full min-h-12 rounded-md border border-dashed border-border/50" />
          )}
        </div>
      </ContextMenuTrigger>
      <ContextMenuContent>
        {host ? (
          <ContextMenuItem
            onSelect={() => hostId !== undefined && setDraft((d) => unplaceHost(d, hostId))}
          >
            Unplace {host.hostname}
          </ContextMenuItem>
        ) : (
          <>
            {[MarkKind.TEACHER, MarkKind.AISLE, MarkKind.DOOR].map((k) => (
              <ContextMenuItem key={k} onSelect={() => mk(k)}>
                {markLabels[k]}
              </ContextMenuItem>
            ))}
            <ContextMenuItem
              onSelect={() =>
                askLabel({ row, col, text: mark?.kind === MarkKind.LABEL ? mark.text : "" })
              }
            >
              Label text...
            </ContextMenuItem>
            {mark && (
              <>
                <ContextMenuSeparator />
                <ContextMenuItem onSelect={() => setDraft((d) => clearMark(d, row, col))}>
                  Clear
                </ContextMenuItem>
              </>
            )}
          </>
        )}
      </ContextMenuContent>
    </ContextMenu>
  );
}
