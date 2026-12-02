// Pure state of one job as seen from the WatchJob stream: snapshot + events -> per host map.

import {
  type Job,
  type JobEvent,
  type JobHost,
  JobHostState,
  JobStatus,
  type WatchJobResponse,
} from "@/gen/rcm/v1/jobs_pb";
import type { JobCellState } from "@/components/ClassroomGrid";

export interface HostRun {
  hostname: string;
  hostId?: bigint;
  state: JobHostState;
  bytesDone: bigint;
  bytesTotal: bigint;
  /** Bytes of the finished host (JobHost.bytes). */
  bytes: bigint;
  message: string;
  errorCode: string;
  error: string;
  exitCode?: number;
  stdout: string;
  stderr: string;
  startedAt?: Date;
  finishedAt?: Date;
}

export interface JobView {
  jobId: bigint;
  status: JobStatus;
  /** Keyed by hostname. */
  hosts: Map<string, HostRun>;
  job?: Job;
  /** True after job_finished or when the loaded job is not running. */
  finished: boolean;
}

export interface JobSummary {
  total: number;
  ok: number;
  running: number;
  pending: number;
  failed: number;
  /** Cancelled and skipped hosts. */
  stopped: number;
}

const date = (t?: { seconds: bigint; nanos: number }) =>
  t ? new Date(Number(t.seconds) * 1000 + Math.floor(t.nanos / 1e6)) : undefined;

function fromJobHost(h: JobHost): HostRun {
  return {
    hostname: h.hostname,
    hostId: h.hostId,
    state: h.state,
    bytesDone: h.bytes,
    bytesTotal: 0n,
    bytes: h.bytes,
    message: "",
    errorCode: h.errorCode,
    error: h.error,
    exitCode: h.exitCode,
    stdout: h.stdout,
    stderr: h.stderr,
    startedAt: date(h.startedAt),
    finishedAt: date(h.finishedAt),
  };
}

/** View of a loaded job (GetJob, or the final refresh after job_finished). */
export function viewFromJob(job: Job): JobView {
  const hosts = new Map<string, HostRun>();
  for (const h of job.hosts) hosts.set(h.hostname, fromJobHost(h));
  return {
    jobId: job.id,
    status: job.status,
    hosts,
    job,
    finished: job.status !== JobStatus.RUNNING && job.status !== JobStatus.UNSPECIFIED,
  };
}

function applyEvent(hosts: Map<string, HostRun>, ev: JobEvent) {
  const prev = hosts.get(ev.hostname);
  const base: HostRun = prev ?? {
    hostname: ev.hostname,
    state: JobHostState.PENDING,
    bytesDone: 0n,
    bytesTotal: 0n,
    bytes: 0n,
    message: "",
    errorCode: "",
    error: "",
    stdout: "",
    stderr: "",
  };
  const failed = ev.state === JobHostState.FAILED;
  hosts.set(ev.hostname, {
    ...base,
    hostId: ev.hostId ?? base.hostId,
    state: ev.state,
    bytesDone: ev.bytesDone,
    bytesTotal: ev.bytesTotal,
    message: ev.message,
    errorCode: ev.errorCode || base.errorCode,
    error: failed && ev.message ? ev.message : base.error,
  });
}

/** Apply one WatchJob message. Messages for another job are ignored. */
export function applyMessage(
  view: JobView | null,
  jobId: bigint,
  msg: WatchJobResponse,
): JobView | null {
  const m = msg.message;
  switch (m.case) {
    case "snapshot": {
      const snap = m.value;
      const next = snap.job ? viewFromJob(snap.job) : emptyView(jobId);
      next.jobId = jobId;
      for (const ev of snap.events) applyEvent(next.hosts, ev);
      return next;
    }
    case "event": {
      if (m.value.jobId !== jobId) return view;
      const cur = view ?? emptyView(jobId);
      const hosts = new Map(cur.hosts);
      applyEvent(hosts, m.value);
      return { ...cur, hosts };
    }
    case "jobFinished": {
      const cur = view ?? emptyView(jobId);
      return { ...cur, status: m.value.status, finished: true };
    }
    default:
      return view;
  }
}

export function emptyView(jobId: bigint): JobView {
  return { jobId, status: JobStatus.RUNNING, hosts: new Map(), finished: false };
}

export function summarize(view: JobView): JobSummary {
  const s: JobSummary = {
    total: view.hosts.size,
    ok: 0,
    running: 0,
    pending: 0,
    failed: 0,
    stopped: 0,
  };
  for (const h of view.hosts.values()) {
    switch (h.state) {
      case JobHostState.OK:
        s.ok++;
        break;
      case JobHostState.RUNNING:
        s.running++;
        break;
      case JobHostState.FAILED:
        s.failed++;
        break;
      case JobHostState.SKIPPED:
      case JobHostState.CANCELLED:
        s.stopped++;
        break;
      default:
        s.pending++;
    }
  }
  return s;
}

/** For example "4/6 ok · 1 running · 1 failed". */
export function summaryText(s: JobSummary): string {
  const parts = [`${s.ok}/${s.total} ok`];
  if (s.running) parts.push(`${s.running} running`);
  if (s.pending) parts.push(`${s.pending} queued`);
  if (s.failed) parts.push(`${s.failed} failed`);
  if (s.stopped) parts.push(`${s.stopped} stopped`);
  return parts.join(" · ");
}

export function cellState(h: HostRun): JobCellState {
  switch (h.state) {
    case JobHostState.RUNNING:
      return {
        state: "running",
        progress: h.bytesTotal > 0n ? Number(h.bytesDone) / Number(h.bytesTotal) : undefined,
      };
    case JobHostState.OK:
      return { state: "ok" };
    case JobHostState.FAILED:
      return { state: "failed" };
    case JobHostState.SKIPPED:
    case JobHostState.CANCELLED:
      return { state: "cancelled" };
    default:
      return { state: "queued" };
  }
}

/** Find the run of a classroom host. Matches the host id first, then the hostname. */
export function runOfHost(
  view: JobView,
  host: { id: bigint; hostname: string },
): HostRun | undefined {
  const byName = view.hosts.get(host.hostname);
  if (byName && (byName.hostId === undefined || byName.hostId === host.id)) return byName;
  for (const r of view.hosts.values()) if (r.hostId === host.id) return r;
  return byName;
}

export function cellStates(
  view: JobView | null,
  hosts: readonly { id: bigint; hostname: string }[],
): Map<bigint, JobCellState> {
  const map = new Map<bigint, JobCellState>();
  if (!view) return map;
  for (const h of hosts) {
    const run = runOfHost(view, h);
    if (run) map.set(h.id, cellState(run));
  }
  return map;
}

/** Host ids of hosts that failed. Used by "Retry failed hosts". */
export function failedHostIds(view: JobView): bigint[] {
  const ids: bigint[] = [];
  for (const h of view.hosts.values())
    if (h.state === JobHostState.FAILED && h.hostId !== undefined) ids.push(h.hostId);
  return ids;
}

/** Host ids of hosts that finished OK. */
export function okHostIds(view: JobView): bigint[] {
  const ids: bigint[] = [];
  for (const h of view.hosts.values())
    if (h.state === JobHostState.OK && h.hostId !== undefined) ids.push(h.hostId);
  return ids;
}

/** True when a host failed because of a wrong manage / sudo password. */
export function hasPasswordFailure(view: JobView, isPw: (code: string) => boolean): boolean {
  for (const h of view.hosts.values()) if (isPw(h.errorCode)) return true;
  return false;
}
