import { useMutation } from "@connectrpc/connect-query";
import { Pencil, Trash2 } from "lucide-react";
import { useState } from "react";
import { NavLink, useNavigate } from "react-router";
import { ClassroomForm } from "@/components/ClassroomForm";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent } from "@/components/ui/dialog";
import { type Classroom, ClassroomService } from "@/gen/rcm/v1/classrooms_pb";
import { useInvalidateAll } from "@/hooks/useInvalidate";
import { toastError } from "@/lib/errors";
import { useClassroomStore } from "@/stores/classroom";
import { cn } from "@/lib/utils";

/** Title, section links and the edit / delete dialog of one classroom. */
export function ClassroomHeader({
  classroom,
  extra,
}: {
  classroom: Classroom;
  extra?: React.ReactNode;
}) {
  const [editing, setEditing] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const navigate = useNavigate();
  const invalidate = useInvalidateAll();
  const clearLast = useClassroomStore((s) => s.setLastClassroomId);
  const del = useMutation(ClassroomService.method.deleteClassroom, {
    onSuccess: async () => {
      clearLast(null);
      await navigate("/classrooms");
      await invalidate();
    },
    onError: (e) => toastError(e, "Delete failed"),
  });
  const base = `/classrooms/${classroom.id}`;
  const link = ({ isActive }: { isActive: boolean }) =>
    cn("rounded-md px-2.5 py-1 text-sm hover:bg-accent", isActive && "bg-accent font-medium");

  return (
    <div className="flex flex-wrap items-center gap-3">
      <h1 className="text-xl font-semibold">{classroom.name}</h1>
      <nav className="flex gap-1">
        <NavLink to={base} end className={link}>
          Overview
        </NavLink>
        <NavLink to={`${base}/hosts`} className={link}>
          Hosts
        </NavLink>
        <NavLink to={`${base}/layout`} className={link}>
          Layout
        </NavLink>
      </nav>
      <div className="ml-auto flex items-center gap-2">
        {extra}
        <Button size="sm" variant="outline" onClick={() => setEditing(true)}>
          <Pencil /> Edit
        </Button>
      </div>
      <Dialog open={editing} onOpenChange={setEditing}>
        <DialogContent>
          {editing && (
            <ClassroomForm
              classroom={classroom}
              onDone={() => setEditing(false)}
              extraActions={
                <Button
                  type="button"
                  variant="destructive"
                  onClick={() => {
                    setEditing(false);
                    setDeleting(true);
                  }}
                >
                  <Trash2 /> Delete
                </Button>
              }
            />
          )}
        </DialogContent>
      </Dialog>
      <ConfirmDialog
        open={deleting}
        onOpenChange={setDeleting}
        title={`Delete classroom "${classroom.name}"?`}
        description="All hosts and the layout of this classroom are deleted."
        onConfirm={() => del.mutate({ id: classroom.id })}
      />
    </div>
  );
}
