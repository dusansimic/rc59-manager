import { Code, ConnectError } from "@connectrpc/connect";
import { type ReactNode, useEffect } from "react";
import { Navigate, useParams } from "react-router";
import type { Classroom } from "@/gen/rcm/v1/classrooms_pb";
import { useClassroom } from "@/hooks/useClassroom";
import { useClassroomStore } from "@/stores/classroom";

/** Loads the classroom from the :id route param and renders children with it. Handles loading, error and not found. */
export function ClassroomPage({ children }: { children: (c: Classroom) => ReactNode }) {
  const { id } = useParams();
  const { classroom, error, isPending, classroomId } = useClassroom(id);
  const setLast = useClassroomStore((s) => s.setLastClassroomId);
  const notFound = error ? ConnectError.from(error).code === Code.NotFound : false;
  useEffect(() => {
    if (classroom && id) setLast(id);
    if (notFound) setLast(null);
  }, [classroom, id, notFound, setLast]);

  if (classroomId === undefined || notFound) return <Navigate to="/classrooms" replace />;
  if (error) return <p className="text-sm text-destructive">{error.message}</p>;
  if (isPending || !classroom) return <p className="text-sm text-muted-foreground">Loading...</p>;
  return <>{children(classroom)}</>;
}
