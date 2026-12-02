import { timestampDate } from "@bufbuild/protobuf/wkt";
import { useQuery } from "@connectrpc/connect-query";
import { format, formatDistance } from "date-fns";
import { ChevronDown, ChevronRight, RotateCcw } from "lucide-react";
import { Fragment, useEffect, useState } from "react";
import { Link, useNavigate, useParams } from "react-router";
import { toast } from "sonner";
import { CollectPath } from "@/components/CollectPath";
import { durationText, formatBytes, HostOutput } from "@/components/HostOutput";
import { ErrorText, HostStateBadge, JobStatusBadge, KindBadge } from "@/components/JobBadges";
import { Button } from "@/components/ui/button";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { ClassroomService } from "@/gen/rcm/v1/classrooms_pb";
import {
  CleanMode,
  ExecRunAs,
  JobKind,
  JobService,
  JobStatus,
  PushConflict,
  PushMode,
  PushOwner,
} from "@/gen/rcm/v1/jobs_pb";
import type { JobParams } from "@/gen/rcm/v1/jobs_pb";
import { useInvalidateAll } from "@/hooks/useInvalidate";
import { useJobWatch } from "@/hooks/useJobWatch";
import { useNow } from "@/hooks/useNow";
import { jobClient } from "@/lib/clients";
import { errorMessage, toastError } from "@/lib/errors";
import { failedHostIds, summarize, summaryText, viewFromJob } from "@/lib/jobState";
import { specFromParams, startJob } from "@/lib/startJob";
import { useJobsStore } from "@/stores/jobs";

const enumName = (e: object, v: number) =>
  (Object.entries(e).find(([k, x]) => x === v && Number.isNaN(Number(k))) ?? ["?"])[0]
    .toLowerCase()
    .replace(/_/g, " ");

/** Readable key / value rows of the job parameters. */
export function paramRows(p: JobParams | undefined): [string, string][] {
  const m = p?.params;
  switch (m?.case) {
    case "push":
      return [
        ["Sources", m.value.sources.join("\n")],
        ["Destination", m.value.dest || "(classroom default)"],
        ["Owner", enumName(PushOwner, m.value.owner)],
        ["Group", m.value.group || "(primary group)"],
        [
          "Mode",
          enumName(PushMode, m.value.mode) +
            (m.value.mode === PushMode.CUSTOM ? ` ${m.value.customMode}` : ""),
        ],
        ["On conflict", enumName(PushConflict, m.value.conflict)],
      ];
    case "collect":
      return [
        ["Source", m.value.source],
        ["Max size", `${m.value.maxMb || 500} MB`],
      ];
    case "exec":
      return [
        ["Command", m.value.command],
        ["Run as", enumName(ExecRunAs, m.value.runAs)],
        ["Timeout", m.value.timeoutS ? `${m.value.timeoutS} s` : "(default)"],
      ];
    case "clean":
      return [
        ["Path", m.value.path],
        ["Mode", enumName(CleanMode, m.value.mode)],
        ["Dry run", m.value.dryRun ? "yes" : "no"],
      ];
    default:
      return [];
  }
}

export function JobDetail() {
  const { id } = useParams();
  let jobId: bigint | undefined;
  try {
    jobId = id ? BigInt(id) : undefined;
  } catch {
    jobId = undefined;
  }
  const navigate = useNavigate();
  const now = useNow(30_000);
  const invalidate = useInvalidateAll();
  const [open, setOpen] = useState<ReadonlySet<string>>(new Set());
  const [retrying, setRetrying] = useState(false);
  const setActiveJob = useJobsStore((s) => s.setActiveJob);

  const q = useQuery(
    JobService.method.getJob,
    { jobId: jobId ?? 0n },
    { enabled: jobId !== undefined },
  );
  const job = q.data?.job;
  const live = useJobWatch(job?.status === JobStatus.RUNNING ? jobId : undefined);
  const liveDone = live?.finished === true;
  useEffect(() => {
    if (liveDone) void invalidate();
  }, [liveDone, invalidate]);

  const classroom = useQuery(
    ClassroomService.method.getClassroom,
    { id: job?.classroomId ?? 0n },
    { enabled: job?.classroomId !== undefined },
  );

  if (jobId === undefined) return <p className="text-sm text-destructive">Bad job id.</p>;
  if (q.error) return <p className="text-sm text-destructive">{errorMessage(q.error)}</p>;
  if (!job) return <p className="text-sm text-muted-foreground">Loading...</p>;

  const view = live ?? viewFromJob(job);
  const shown = view.job ?? job;
  const running = !view.finished;
  const summary = summarize(view);
  const created = shown.createdAt ? timestampDate(shown.createdAt) : undefined;
  const finishedAt = shown.finishedAt ? timestampDate(shown.finishedAt) : undefined;
  const hostById = new Map((classroom.data?.classroom?.hosts ?? []).map((h) => [h.id, h]));
  const rows = [...view.hosts.values()].sort((a, b) =>
    a.hostname.localeCompare(b.hostname, undefined, { numeric: true }),
  );
  const failed = failedHostIds(view);
  const spec = specFromParams(shown.params);
  // Accounts of the job. Old jobs have none: use the defaults of the classroom.
  const manageId = shown.manageAccountId ?? classroom.data?.classroom?.manageAccountId;
  const targetId = shown.targetAccountId ?? classroom.data?.classroom?.targetAccountId;
  const canRetry =
    !running &&
    failed.length > 0 &&
    spec !== null &&
    shown.classroomId !== undefined &&
    manageId !== undefined &&
    targetId !== undefined;

  const retry = async () => {
    if (!spec || shown.classroomId === undefined) return;
    if (manageId === undefined || targetId === undefined) return;
    setRetrying(true);
    try {
      const newId = await startJob(
        {
          classroomId: shown.classroomId,
          hostIds: failed,
          manageAccountId: manageId,
          targetAccountId: targetId,
        },
        spec,
      );
      if (newId !== null) {
        setActiveJob(shown.classroomId.toString(), newId);
        toast.success(`Job #${newId} started on ${failed.length} host(s)`);
        await navigate(`/jobs/${newId}`);
      }
    } catch (e) {
      toastError(e, "Retry failed");
    } finally {
      setRetrying(false);
    }
  };

  const cancel = async () => {
    try {
      await jobClient.cancelJob({ jobId });
    } catch (e) {
      toastError(e, "Cancel failed");
    }
  };

  const toggle = (name: string) =>
    setOpen((s) => {
      const n = new Set(s);
      if (n.has(name)) n.delete(name);
      else n.add(name);
      return n;
    });
  const classroomName = classroom.data?.classroom?.name;

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="text-xl font-semibold">Job #{shown.id.toString()}</h1>
        <KindBadge kind={shown.kind} />
        <JobStatusBadge status={view.status} />
        <span className="text-sm text-muted-foreground">{summaryText(summary)}</span>
        <div className="ml-auto flex gap-2">
          {running && (
            <Button size="sm" variant="outline" onClick={() => void cancel()}>
              Cancel
            </Button>
          )}
          {canRetry && (
            <Button size="sm" disabled={retrying} onClick={() => void retry()}>
              <RotateCcw /> Retry failed hosts ({failed.length})
            </Button>
          )}
        </div>
      </div>

      <div className="grid gap-x-6 gap-y-1 text-sm sm:grid-cols-[auto_1fr]">
        <span className="text-muted-foreground">Classroom</span>
        <span>
          {shown.classroomId !== undefined ? (
            <Link className="underline" to={`/classrooms/${shown.classroomId}`}>
              {classroomName ?? `#${shown.classroomId}`}
            </Link>
          ) : (
            "(deleted)"
          )}
        </span>
        <span className="text-muted-foreground">Started</span>
        <span title={created ? format(created, "yyyy-MM-dd HH:mm:ss") : undefined}>
          {created
            ? `${formatDistance(created, now, { addSuffix: true })} (${format(created, "yyyy-MM-dd HH:mm:ss")})`
            : "—"}
        </span>
        {finishedAt && (
          <>
            <span className="text-muted-foreground">Finished</span>
            <span>{format(finishedAt, "yyyy-MM-dd HH:mm:ss")}</span>
          </>
        )}
        {paramRows(shown.params).map(([k, v]) => (
          <Fragment key={k}>
            <span className="text-muted-foreground">{k}</span>
            <span className="font-mono text-xs break-all whitespace-pre-wrap">{v}</span>
          </Fragment>
        ))}
      </div>

      {shown.kind === JobKind.COLLECT && view.finished && summary.ok > 0 && (
        <CollectPath view={view} />
      )}

      <Table>
        <TableHeader>
          <TableRow>
            <TableHead className="w-8" />
            <TableHead>Host</TableHead>
            <TableHead>Status</TableHead>
            <TableHead>Error</TableHead>
            <TableHead className="text-right">Data</TableHead>
            <TableHead className="text-right">Time</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.map((r) => {
            const isOpen = open.has(r.hostname);
            const host = r.hostId !== undefined ? hostById.get(r.hostId) : undefined;
            return (
              <Fragment key={r.hostname}>
                <TableRow className="cursor-pointer" onClick={() => toggle(r.hostname)}>
                  <TableCell>
                    {isOpen ? (
                      <ChevronDown className="size-4" />
                    ) : (
                      <ChevronRight className="size-4" />
                    )}
                  </TableCell>
                  <TableCell className="font-mono">{r.hostname}</TableCell>
                  <TableCell>
                    <HostStateBadge state={r.state} />
                  </TableCell>
                  <TableCell>
                    <ErrorText code={r.errorCode} />
                  </TableCell>
                  <TableCell className="text-right tabular-nums">
                    {r.bytes > 0n ? formatBytes(r.bytes) : "—"}
                  </TableCell>
                  <TableCell className="text-right tabular-nums">
                    {durationText(r) || "—"}
                  </TableCell>
                </TableRow>
                {isOpen && (
                  <TableRow>
                    <TableCell />
                    <TableCell colSpan={5}>
                      <HostOutput
                        run={r}
                        endpoint={
                          host ? `${host.address || host.hostname}:${host.port}` : undefined
                        }
                      />
                    </TableCell>
                  </TableRow>
                )}
              </Fragment>
            );
          })}
        </TableBody>
      </Table>
    </div>
  );
}
