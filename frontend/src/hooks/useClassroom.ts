import { useQuery } from "@connectrpc/connect-query";
import { ClassroomService } from "@/gen/rcm/v1/classrooms_pb";

export function useClassroom(id: string | undefined) {
  let big: bigint | undefined;
  try {
    big = id ? BigInt(id) : undefined;
  } catch {
    big = undefined;
  }
  const q = useQuery(
    ClassroomService.method.getClassroom,
    { id: big ?? 0n },
    { enabled: big !== undefined },
  );
  return { ...q, classroom: q.data?.classroom, classroomId: big };
}
