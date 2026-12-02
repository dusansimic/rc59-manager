import { DoorOpen, GraduationCap } from "lucide-react";
import { MarkKind } from "@/gen/rcm/v1/classrooms_pb";
import { markLabels } from "@/lib/layout";
import { cn } from "@/lib/utils";

/** Visual for a non-host cell (teacher desk, aisle, door, label). */
export function MarkView({
  kind,
  text,
  className,
}: {
  kind: MarkKind;
  text: string;
  className?: string;
}) {
  return (
    <div
      className={cn(
        "flex h-full w-full items-center justify-center gap-1 rounded-md px-1 text-center text-[11px] leading-tight",
        kind === MarkKind.TEACHER &&
          "border border-dashed border-amber-500/60 bg-amber-500/10 text-amber-300",
        kind === MarkKind.AISLE &&
          "bg-[repeating-linear-gradient(45deg,transparent,transparent_4px,var(--muted)_4px,var(--muted)_5px)] text-muted-foreground",
        kind === MarkKind.DOOR && "border border-sky-500/50 bg-sky-500/10 text-sky-300",
        kind === MarkKind.LABEL && "text-muted-foreground italic",
        className,
      )}
    >
      {kind === MarkKind.TEACHER && <GraduationCap className="size-3.5 shrink-0" />}
      {kind === MarkKind.DOOR && <DoorOpen className="size-3.5 shrink-0" />}
      <span className="truncate">
        {kind === MarkKind.LABEL ? text : kind === MarkKind.AISLE ? "" : text || markLabels[kind]}
      </span>
    </div>
  );
}
