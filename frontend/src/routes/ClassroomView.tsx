import { Grid3x3, ListChecks } from "lucide-react";
import { useEffect, useState } from "react";
import { Link } from "react-router";
import { ClassroomGrid } from "@/components/ClassroomGrid";
import { ClassroomHeader } from "@/components/ClassroomHeader";
import { ClassroomPage } from "@/components/ClassroomPage";
import { HostOutputSheet } from "@/components/HostOutputSheet";
import { JobSummaryBar } from "@/components/JobSummaryBar";
import { ActionPanel } from "@/components/ops/ActionPanel";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import type { Classroom } from "@/gen/rcm/v1/classrooms_pb";
import { JobStatus } from "@/gen/rcm/v1/jobs_pb";
import { useInvalidateAll } from "@/hooks/useInvalidate";
import { useJobWatch } from "@/hooks/useJobWatch";
import { useStatusWatch } from "@/hooks/useStatusWatch";
import { jobClient } from "@/lib/clients";
import { toastError } from "@/lib/errors";
import { isPasswordError } from "@/lib/jobErrors";
import { cellStates, hasPasswordFailure, runOfHost } from "@/lib/jobState";
import { countOnline } from "@/lib/status";
import {
  emptySelection,
  invert,
  prune,
  selectAll,
  selectNone,
  selectOnline,
  selectRect,
  toggle,
  toggleCol,
  toggleRow,
} from "@/lib/selection";
import { useClassroomStore } from "@/stores/classroom";
import { useJobsStore } from "@/stores/jobs";

export function ClassroomView() {
  return <ClassroomPage>{(c) => <View classroom={c} />}</ClassroomPage>;
}

function View({ classroom }: { classroom: Classroom }) {
  const key = classroom.id.toString();
  const stored = useClassroomStore((s) => s.selection[key]);
  const setSelection = useClassroomStore((s) => s.setSelection);
  const status = useStatusWatch(classroom.id);
  const hosts = classroom.hosts.map((h) => ({
    id: h.id,
    enabled: h.enabled,
    online: status.get(h.id) === "online",
    row: h.gridRow,
    col: h.gridCol,
  }));
  const selected = prune(stored ?? emptySelection, hosts);
  const set = (s: ReadonlySet<bigint>) => setSelection(key, s);
  const online = countOnline(status, classroom.hosts);

  // Job overlay. The active job id is kept in the store, so the stream is opened again on remount.
  const activeJobId = useJobsStore((s) => s.activeJob[key]);
  const setActiveJob = useJobsStore((s) => s.setActiveJob);
  const view = useJobWatch(activeJobId);
  const invalidate = useInvalidateAll();
  const [sheetHost, setSheetHost] = useState<bigint | null>(null);
  const [cancelling, setCancelling] = useState(false);

  // After a page reload: pick up a job that still runs for this classroom.
  useEffect(() => {
    if (activeJobId !== undefined) return;
    let dead = false;
    jobClient
      .listJobs({ classroomId: classroom.id, pageSize: 1 })
      .then((r) => {
        const j = r.jobs[0];
        if (!dead && j && j.status === JobStatus.RUNNING) setActiveJob(key, j.id);
      })
      .catch(() => undefined);
    return () => {
      dead = true;
    };
  }, [activeJobId, classroom.id, key, setActiveJob]);

  // A wrong password locks the account on the server. Refresh the lock state.
  const pwFailed = view ? hasPasswordFailure(view, isPasswordError) : false;
  useEffect(() => {
    if (pwFailed) void invalidate();
  }, [pwFailed, invalidate]);

  const cancel = async () => {
    if (activeJobId === undefined) return;
    setCancelling(true);
    try {
      await jobClient.cancelJob({ jobId: activeJobId });
    } catch (e) {
      toastError(e, "Cancel failed");
    } finally {
      setCancelling(false);
    }
  };

  const sheetClassHost = classroom.hosts.find((h) => h.id === sheetHost);
  const sheetRun = view && sheetClassHost ? runOfHost(view, sheetClassHost) : undefined;

  return (
    <div className="space-y-4">
      <ClassroomHeader
        classroom={classroom}
        extra={
          <Badge variant="outline" className="text-emerald-400">
            {online} online
          </Badge>
        }
      />
      <div className="flex flex-wrap items-center gap-2 text-sm">
        <span className="text-muted-foreground">
          {classroom.hostCount} hosts · {online} online · {selected.size} selected
        </span>
        <div className="ml-2 flex gap-1">
          <Button size="xs" variant="outline" onClick={() => set(selectAll(hosts))}>
            All
          </Button>
          <Button size="xs" variant="outline" onClick={() => set(selectNone())}>
            None
          </Button>
          <Button size="xs" variant="outline" onClick={() => set(invert(selected, hosts))}>
            Invert
          </Button>
          <Button size="xs" variant="outline" onClick={() => set(selectOnline(hosts))}>
            Online only
          </Button>
        </div>
        <div className="ml-auto flex gap-1">
          <Button size="xs" variant="ghost" asChild>
            <Link to={`/classrooms/${key}/hosts`}>
              <ListChecks /> Hosts
            </Link>
          </Button>
          <Button size="xs" variant="ghost" asChild>
            <Link to={`/classrooms/${key}/layout`}>
              <Grid3x3 /> Layout
            </Link>
          </Button>
        </div>
      </div>
      {classroom.hosts.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          No hosts yet. Add them on the{" "}
          <Link className="underline" to={`/classrooms/${key}/hosts`}>
            Hosts
          </Link>{" "}
          page.
        </p>
      ) : (
        <ClassroomGrid
          rows={classroom.gridRows}
          cols={classroom.gridCols}
          hosts={classroom.hosts}
          marks={classroom.marks}
          selected={selected}
          statusMap={status}
          jobStateMap={cellStates(view, classroom.hosts)}
          onCellClick={(h, e) => {
            // While a job overlay is shown, a click opens the output. Ctrl / Cmd + click selects.
            if (view && !(e.ctrlKey || e.metaKey) && runOfHost(view, h)) setSheetHost(h.id);
            else if (h.enabled) set(toggle(selected, h.id));
          }}
          onRectSelect={(a, b, additive) => set(selectRect(selected, hosts, a, b, additive))}
          onRowHeaderClick={(r) => set(toggleRow(selected, hosts, r))}
          onColHeaderClick={(c) => set(toggleCol(selected, hosts, c))}
        />
      )}
      {view && (
        <JobSummaryBar
          view={view}
          cancelling={cancelling}
          onCancel={() => void cancel()}
          onDismiss={() => setActiveJob(key, undefined)}
        />
      )}
      {classroom.hosts.length > 0 && (
        <ActionPanel
          classroom={classroom}
          hostIds={[...selected]}
          view={view}
          onStarted={(id) => setActiveJob(key, id)}
        />
      )}
      <HostOutputSheet
        open={sheetHost !== null && sheetClassHost !== undefined}
        onOpenChange={(o) => !o && setSheetHost(null)}
        hostname={sheetClassHost?.hostname ?? ""}
        endpoint={
          sheetClassHost
            ? `${sheetClassHost.address || sheetClassHost.hostname}:${sheetClassHost.port}`
            : undefined
        }
        run={sheetRun}
      />
    </div>
  );
}
