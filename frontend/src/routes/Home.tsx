import { Navigate } from "react-router";
import { useClassroomStore } from "@/stores/classroom";

/** / redirects to the last opened classroom, or to /classrooms. */
export function Home() {
  const last = useClassroomStore((s) => s.lastClassroomId);
  return <Navigate to={last ? `/classrooms/${last}` : "/classrooms"} replace />;
}
