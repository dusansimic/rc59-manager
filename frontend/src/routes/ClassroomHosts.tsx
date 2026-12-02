import { useMutation } from "@connectrpc/connect-query";
import { Pencil, Plus, Trash2, Wand2 } from "lucide-react";
import { useState } from "react";
import { ClassroomHeader } from "@/components/ClassroomHeader";
import { ClassroomPage } from "@/components/ClassroomPage";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { GeneratorForm } from "@/components/GeneratorForm";
import { HostForm } from "@/components/HostForm";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Dialog, DialogContent } from "@/components/ui/dialog";
import { Switch } from "@/components/ui/switch";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { type Classroom, ClassroomService, type Host } from "@/gen/rcm/v1/classrooms_pb";
import { useInvalidateAll } from "@/hooks/useInvalidate";
import { naturalCompare } from "@/lib/layout";
import { toastError } from "@/lib/errors";

export function ClassroomHosts() {
  return <ClassroomPage>{(c) => <Hosts classroom={c} />}</ClassroomPage>;
}

type Dlg = { kind: "add" } | { kind: "edit"; host: Host } | { kind: "generate" } | null;

function Hosts({ classroom }: { classroom: Classroom }) {
  const invalidate = useInvalidateAll();
  const [dlg, setDlg] = useState<Dlg>(null);
  const [checked, setChecked] = useState<ReadonlySet<bigint>>(new Set());
  const [confirmDelete, setConfirmDelete] = useState(false);
  const hosts = [...classroom.hosts].sort((a, b) => naturalCompare(a.hostname, b.hostname));
  const ids = new Set(hosts.map((h) => h.id));
  // Only ids that still exist count as checked.
  const sel = new Set([...checked].filter((id) => ids.has(id)));
  const allChecked = hosts.length > 0 && sel.size === hosts.length;

  const del = useMutation(ClassroomService.method.deleteHosts, {
    onSuccess: async () => {
      setChecked(new Set());
      await invalidate();
    },
    onError: (e) => toastError(e, "Delete failed"),
  });
  const update = useMutation(ClassroomService.method.updateHost, {
    onSuccess: invalidate,
    onError: (e) => toastError(e, "Update failed"),
  });

  const toggle = (id: bigint, on: boolean) => {
    const n = new Set(sel);
    if (on) n.add(id);
    else n.delete(id);
    setChecked(n);
  };

  return (
    <div className="space-y-4">
      <ClassroomHeader classroom={classroom} />
      <div className="flex flex-wrap items-center gap-2">
        <Button size="sm" onClick={() => setDlg({ kind: "add" })}>
          <Plus /> Add host
        </Button>
        <Button size="sm" variant="outline" onClick={() => setDlg({ kind: "generate" })}>
          <Wand2 /> Generate
        </Button>
        <span className="text-sm text-muted-foreground">{hosts.length} hosts</span>
        {sel.size > 0 && (
          <Button
            size="sm"
            variant="destructive"
            className="ml-auto"
            onClick={() => setConfirmDelete(true)}
          >
            <Trash2 /> Delete {sel.size} selected
          </Button>
        )}
      </div>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead className="w-8">
              <Checkbox
                aria-label="Select all"
                checked={allChecked}
                onCheckedChange={(v) => setChecked(v === true ? new Set(ids) : new Set())}
              />
            </TableHead>
            <TableHead>Hostname</TableHead>
            <TableHead>Address</TableHead>
            <TableHead className="w-16">Port</TableHead>
            <TableHead>Label</TableHead>
            <TableHead className="w-20">Enabled</TableHead>
            <TableHead className="w-28">Grid</TableHead>
            <TableHead className="w-12" />
          </TableRow>
        </TableHeader>
        <TableBody>
          {hosts.map((h) => (
            <TableRow key={h.id.toString()} data-state={sel.has(h.id) ? "selected" : undefined}>
              <TableCell>
                <Checkbox
                  aria-label={`Select ${h.hostname}`}
                  checked={sel.has(h.id)}
                  onCheckedChange={(v) => toggle(h.id, v === true)}
                />
              </TableCell>
              <TableCell className="py-1 font-mono">{h.hostname}</TableCell>
              <TableCell className="py-1 font-mono text-muted-foreground">
                {h.address ?? ""}
              </TableCell>
              <TableCell className="py-1">{h.port}</TableCell>
              <TableCell className="py-1">{h.label ?? ""}</TableCell>
              <TableCell className="py-1">
                <Switch
                  size="sm"
                  aria-label={`Enable ${h.hostname}`}
                  checked={h.enabled}
                  onCheckedChange={(enabled) =>
                    update.mutate({
                      id: h.id,
                      hostname: h.hostname,
                      address: h.address,
                      port: h.port,
                      label: h.label,
                      enabled,
                    })
                  }
                />
              </TableCell>
              <TableCell className="py-1 text-muted-foreground">
                {h.gridRow !== undefined && h.gridCol !== undefined
                  ? `row ${h.gridRow + 1}, col ${h.gridCol + 1}`
                  : "unplaced"}
              </TableCell>
              <TableCell className="py-1">
                <Button
                  size="icon-xs"
                  variant="ghost"
                  aria-label="Edit"
                  onClick={() => setDlg({ kind: "edit", host: h })}
                >
                  <Pencil />
                </Button>
              </TableCell>
            </TableRow>
          ))}
          {hosts.length === 0 && (
            <TableRow>
              <TableCell colSpan={8} className="text-center text-muted-foreground">
                No hosts. Use Generate for a name rule, or Add host.
              </TableCell>
            </TableRow>
          )}
        </TableBody>
      </Table>
      <Dialog open={dlg !== null} onOpenChange={(o) => !o && setDlg(null)}>
        <DialogContent className={dlg?.kind === "generate" ? "sm:max-w-lg" : undefined}>
          {dlg?.kind === "add" && (
            <HostForm classroomId={classroom.id} onDone={() => setDlg(null)} />
          )}
          {dlg?.kind === "edit" && (
            <HostForm classroomId={classroom.id} host={dlg.host} onDone={() => setDlg(null)} />
          )}
          {dlg?.kind === "generate" && (
            <GeneratorForm classroomId={classroom.id} onDone={() => setDlg(null)} />
          )}
        </DialogContent>
      </Dialog>
      <ConfirmDialog
        open={confirmDelete}
        onOpenChange={setConfirmDelete}
        title={`Delete ${sel.size} hosts?`}
        description="Their layout positions are removed too."
        onConfirm={() => del.mutate({ classroomId: classroom.id, hostIds: [...sel] })}
      />
    </div>
  );
}
