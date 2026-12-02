import { timestampDate } from "@bufbuild/protobuf/wkt";
import { useQuery } from "@connectrpc/connect-query";
import { format, formatDistance } from "date-fns";
import { ChevronLeft, ChevronRight } from "lucide-react";
import { useState } from "react";
import { Link, useNavigate } from "react-router";
import { JobStatusBadge, KindBadge } from "@/components/JobBadges";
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
import { JobService, JobStatus } from "@/gen/rcm/v1/jobs_pb";
import { useNow } from "@/hooks/useNow";
import { errorMessage } from "@/lib/errors";

const PAGE_SIZE = 25;

export function Jobs() {
  // Page tokens of the pages already seen. The last item is the current page ("" = first).
  const [tokens, setTokens] = useState<string[]>([""]);
  const token = tokens[tokens.length - 1] ?? "";
  const navigate = useNavigate();
  const now = useNow(30_000);
  const jobs = useQuery(
    JobService.method.listJobs,
    { pageSize: PAGE_SIZE, pageToken: token },
    {
      // Running jobs change their counters.
      refetchInterval: (q) =>
        q.state.data?.jobs.some((j) => j.status === JobStatus.RUNNING) ? 3000 : false,
    },
  );
  const classrooms = useQuery(ClassroomService.method.listClassrooms, {});
  const names = new Map((classrooms.data?.classrooms ?? []).map((c) => [c.id, c.name]));
  const next = jobs.data?.nextPageToken;

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between">
        <h1 className="text-xl font-semibold">Jobs</h1>
        <div className="flex items-center gap-1">
          <Button
            size="sm"
            variant="outline"
            disabled={tokens.length <= 1}
            onClick={() => setTokens((t) => t.slice(0, -1))}
          >
            <ChevronLeft /> Newer
          </Button>
          <Button
            size="sm"
            variant="outline"
            disabled={!next}
            onClick={() => next && setTokens((t) => [...t, next])}
          >
            Older <ChevronRight />
          </Button>
        </div>
      </div>
      {jobs.error && <p className="text-sm text-destructive">{errorMessage(jobs.error)}</p>}
      {jobs.isPending && <p className="text-sm text-muted-foreground">Loading...</p>}
      {jobs.data && jobs.data.jobs.length === 0 && (
        <p className="text-sm text-muted-foreground">No jobs yet.</p>
      )}
      {jobs.data && jobs.data.jobs.length > 0 && (
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Job</TableHead>
              <TableHead>Classroom</TableHead>
              <TableHead>Started</TableHead>
              <TableHead>Status</TableHead>
              <TableHead className="text-right">OK</TableHead>
              <TableHead className="text-right">Failed</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {jobs.data.jobs.map((j) => {
              const created = j.createdAt ? timestampDate(j.createdAt) : undefined;
              return (
                <TableRow
                  key={j.id.toString()}
                  className="cursor-pointer"
                  onClick={() => void navigate(`/jobs/${j.id}`)}
                >
                  <TableCell>
                    <Link
                      to={`/jobs/${j.id}`}
                      className="flex items-center gap-2"
                      onClick={(e) => e.stopPropagation()}
                    >
                      <span className="font-mono text-xs text-muted-foreground">#{j.id}</span>
                      <KindBadge kind={j.kind} />
                    </Link>
                  </TableCell>
                  <TableCell>
                    {j.classroomId !== undefined
                      ? (names.get(j.classroomId) ?? `#${j.classroomId}`)
                      : "—"}
                  </TableCell>
                  <TableCell
                    title={created ? format(created, "yyyy-MM-dd HH:mm:ss") : undefined}
                    className="text-muted-foreground"
                  >
                    {created ? formatDistance(created, now, { addSuffix: true }) : "—"}
                  </TableCell>
                  <TableCell>
                    <JobStatusBadge status={j.status} />
                  </TableCell>
                  <TableCell className="text-right tabular-nums">
                    {j.hostsOk}/{j.hostsTotal}
                  </TableCell>
                  <TableCell className="text-right tabular-nums">
                    {j.hostsFailed > 0 ? <span className="text-red-400">{j.hostsFailed}</span> : 0}
                  </TableCell>
                </TableRow>
              );
            })}
          </TableBody>
        </Table>
      )}
    </div>
  );
}
