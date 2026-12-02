import { Link } from "react-router";
import { AlertTriangle, ExternalLink, X } from "lucide-react";
import { CollectPath } from "@/components/CollectPath";
import { JobStatusBadge, KindBadge } from "@/components/JobBadges";
import { Button } from "@/components/ui/button";
import { JobKind, JobStatus } from "@/gen/rcm/v1/jobs_pb";
import { isPasswordError } from "@/lib/jobErrors";
import { hasPasswordFailure, summarize, summaryText, type JobView } from "@/lib/jobState";

/** Summary line of the running (or last) job of a classroom with Cancel / Clear. */
export function JobSummaryBar({
  view,
  onCancel,
  onDismiss,
  cancelling,
}: {
  view: JobView;
  onCancel: () => void;
  onDismiss: () => void;
  cancelling?: boolean;
}) {
  const s = summarize(view);
  const running = !view.finished;
  const pw = hasPasswordFailure(view, isPasswordError);
  const done = s.ok + s.failed + s.stopped;
  return (
    <div className="space-y-2 rounded-lg border p-3">
      {pw && (
        <div className="flex items-center gap-2 rounded-md border border-red-500/40 bg-red-500/10 p-2 text-sm text-red-300">
          <AlertTriangle className="size-4 shrink-0" />
          Password wrong – account locked again. Unlock it with the right password and start again.
        </div>
      )}
      <div className="flex flex-wrap items-center gap-2 text-sm">
        {view.job && <KindBadge kind={view.job.kind} />}
        <span className="font-medium">{summaryText(s)}</span>
        {!running && <JobStatusBadge status={view.status} />}
        <div className="ml-auto flex items-center gap-1">
          <Button size="xs" variant="ghost" asChild>
            <Link to={`/jobs/${view.jobId}`}>
              <ExternalLink /> Details
            </Link>
          </Button>
          {running ? (
            <Button size="xs" variant="outline" disabled={cancelling} onClick={onCancel}>
              Cancel
            </Button>
          ) : (
            <Button size="xs" variant="ghost" onClick={onDismiss}>
              <X /> Clear
            </Button>
          )}
        </div>
      </div>
      {running && s.total > 0 && (
        <div className="h-1 overflow-hidden rounded bg-muted">
          <div
            className="h-full bg-sky-400 transition-all"
            style={{ width: `${Math.round((done / s.total) * 100)}%` }}
          />
        </div>
      )}
      {view.finished &&
        view.job?.kind === JobKind.COLLECT &&
        view.status !== JobStatus.CANCELLED &&
        s.ok > 0 && <CollectPath view={view} />}
      {view.finished && s.failed > 0 && (
        <p className="text-xs text-muted-foreground">
          Click a host to see its output. Ctrl + click changes the selection.
        </p>
      )}
    </div>
  );
}
