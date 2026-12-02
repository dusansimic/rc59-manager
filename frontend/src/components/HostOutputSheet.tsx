import { HostOutput } from "@/components/HostOutput";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import type { HostRun } from "@/lib/jobState";

/** Side sheet with the state and output of one host in a job. */
export function HostOutputSheet({
  open,
  onOpenChange,
  hostname,
  endpoint,
  run,
}: {
  open: boolean;
  onOpenChange: (o: boolean) => void;
  hostname: string;
  endpoint?: string;
  run?: HostRun;
}) {
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className="w-full overflow-y-auto sm:max-w-xl">
        <SheetHeader>
          <SheetTitle className="font-mono">{hostname}</SheetTitle>
          <SheetDescription>Result of this host in the current job.</SheetDescription>
        </SheetHeader>
        <div className="px-4 pb-4">
          {run ? (
            <HostOutput run={run} endpoint={endpoint} />
          ) : (
            <p className="text-sm text-muted-foreground">This host is not part of the job.</p>
          )}
        </div>
      </SheetContent>
    </Sheet>
  );
}
