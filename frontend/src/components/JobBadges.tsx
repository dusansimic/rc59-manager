import { Badge } from "@/components/ui/badge";
import { JobHostState, JobKind, JobStatus } from "@/gen/rcm/v1/jobs_pb";
import { describeError, toneClass } from "@/lib/jobErrors";
import { cn } from "@/lib/utils";

export const kindLabels: Record<JobKind, string> = {
  [JobKind.UNSPECIFIED]: "?",
  [JobKind.PUSH]: "Push",
  [JobKind.COLLECT]: "Collect",
  [JobKind.EXEC]: "Run",
  [JobKind.CLEAN]: "Clean",
  [JobKind.VERIFY]: "Verify",
};

export function KindBadge({ kind }: { kind: JobKind }) {
  return <Badge variant="secondary">{kindLabels[kind]}</Badge>;
}

const statusInfo: Record<JobStatus, { label: string; cls: string }> = {
  [JobStatus.UNSPECIFIED]: { label: "?", cls: "" },
  [JobStatus.RUNNING]: { label: "Running", cls: "text-sky-400" },
  [JobStatus.DONE]: { label: "Done", cls: "text-emerald-400" },
  [JobStatus.FAILED]: { label: "Failed", cls: "text-red-400" },
  [JobStatus.CANCELLED]: { label: "Cancelled", cls: "text-muted-foreground" },
};

export function JobStatusBadge({ status }: { status: JobStatus }) {
  const i = statusInfo[status];
  return (
    <Badge variant="outline" className={i.cls}>
      {i.label}
    </Badge>
  );
}

const hostInfo: Record<JobHostState, { label: string; cls: string }> = {
  [JobHostState.UNSPECIFIED]: { label: "?", cls: "" },
  [JobHostState.PENDING]: { label: "Queued", cls: "text-muted-foreground" },
  [JobHostState.RUNNING]: { label: "Running", cls: "text-sky-400" },
  [JobHostState.OK]: { label: "OK", cls: "text-emerald-400" },
  [JobHostState.FAILED]: { label: "Failed", cls: "text-red-400" },
  [JobHostState.SKIPPED]: { label: "Skipped", cls: "text-muted-foreground" },
  [JobHostState.CANCELLED]: { label: "Cancelled", cls: "text-muted-foreground" },
};

export function HostStateBadge({ state }: { state: JobHostState }) {
  const i = hostInfo[state];
  return (
    <Badge variant="outline" className={i.cls}>
      {i.label}
    </Badge>
  );
}

/** Error code as short colored text. Nothing for an empty code. */
export function ErrorText({ code, className }: { code: string; className?: string }) {
  if (!code) return null;
  const i = describeError(code);
  return (
    <span className={cn("text-xs", toneClass[i.tone], className)} title={i.hint}>
      {i.label}
    </span>
  );
}
