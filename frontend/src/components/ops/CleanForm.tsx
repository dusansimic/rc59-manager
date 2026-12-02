import { useForm, useStore } from "@tanstack/react-form";
import { Eye, Trash2 } from "lucide-react";
import { type Dispatch, useState } from "react";
import { FormField } from "@/components/FormField";
import { HostStateBadge } from "@/components/JobBadges";
import { OptionSelect, type OpCtx, SubmitButton } from "@/components/ops/shared";
import { TypeToConfirmDialog } from "@/components/ops/TypeToConfirmDialog";
import { Input } from "@/components/ui/input";
import { CleanMode, JobHostState, JobStatus } from "@/gen/rcm/v1/jobs_pb";
import {
  canDelete,
  type CleanAction,
  type CleanFlow,
  cleanKey,
  initialCleanFlow,
  settleFlow,
} from "@/lib/cleanFlow";
import { parseCleanOutput } from "@/lib/cleanOutput";
import { okHostIds, type JobView } from "@/lib/jobState";
import { cn } from "@/lib/utils";

type Mode = "contents" | "folder";

/**
 * Clean tab. The flow is: dry run, look at the listing, then delete after typing the classroom name.
 * The flow state lives in the action panel, so it survives a tab switch.
 */
export function CleanForm({
  ctx,
  flow,
  dispatch,
  view,
  hostIds,
  manageId,
  targetId,
}: {
  ctx: OpCtx;
  flow: CleanFlow;
  dispatch: Dispatch<CleanAction>;
  /** View of the active job. The dry run result comes from it. */
  view: JobView | null;
  hostIds: bigint[];
  manageId?: bigint;
  targetId?: bigint;
}) {
  const [confirming, setConfirming] = useState(false);
  const form = useForm({
    defaultValues: { path: "", mode: "contents" as Mode },
    onSubmit: async ({ value }) => {
      const key = cleanKey({ ...value, manageId, targetId, hostIds });
      const jobId = await ctx.start({
        kind: "clean",
        params: {
          path: value.path.trim(),
          mode: value.mode === "folder" ? CleanMode.FOLDER : CleanMode.CONTENTS,
          dryRun: true,
        },
      });
      if (jobId !== null) dispatch({ type: "start-dry", key, jobId });
    },
  });
  const values = useStore(form.store, (s) => s.values);
  const key = cleanKey({ ...values, manageId, targetId, hostIds });

  // A finished dry run of this flow is applied while rendering. A changed form (key) shows no dry run.
  const finished =
    view && view.finished && view.jobId === flow.dryJobId
      ? { jobId: view.jobId, ok: view.status !== JobStatus.CANCELLED, okHostIds: okHostIds(view) }
      : null;
  const settled = settleFlow(flow, finished);
  const current = settled.key === key ? settled : initialCleanFlow;
  const deletable = canDelete(current, key);
  const showResult = view && view.jobId === current.dryJobId && current.phase !== "idle";

  const doDelete = async () => {
    dispatch({
      type: "settle",
      jobId: settled.dryJobId ?? 0n,
      ok: true,
      okHostIds: settled.okHostIds,
    });
    dispatch({ type: "start-delete", key });
    await ctx.start(
      {
        kind: "clean",
        params: {
          path: values.path.trim(),
          mode: values.mode === "folder" ? CleanMode.FOLDER : CleanMode.CONTENTS,
          dryRun: false,
        },
      },
      current.okHostIds,
    );
    // A new dry run is needed for the next delete.
    dispatch({ type: "reset" });
  };

  return (
    <div className="space-y-3">
      <form
        className="grid gap-3 sm:grid-cols-2"
        onSubmit={(e) => {
          e.preventDefault();
          void form.handleSubmit();
        }}
      >
        <form.Field
          name="path"
          validators={{ onSubmit: ({ value }) => (value.trim() ? undefined : "Required") }}
        >
          {(f) => (
            <FormField
              label="Path on the hosts"
              htmlFor="clean-path"
              errors={f.state.meta.errors}
              hint="Must be inside the target home folder. Example: {home}/Desktop/exam"
            >
              <Input
                id="clean-path"
                className="font-mono"
                value={f.state.value}
                onChange={(e) => f.handleChange(e.target.value)}
              />
            </FormField>
          )}
        </form.Field>
        <form.Field name="mode">
          {(f) => (
            <FormField label="Mode" htmlFor="clean-mode">
              <OptionSelect
                id="clean-mode"
                value={f.state.value}
                onChange={f.handleChange}
                options={[
                  { value: "contents", label: "Delete contents, keep the folder" },
                  { value: "folder", label: "Delete the folder" },
                ]}
              />
            </FormField>
          )}
        </form.Field>
        <div className="flex flex-wrap items-center gap-2 sm:col-span-2">
          <SubmitButton
            ctx={ctx}
            label="Dry run"
            variant="outline"
            icon={<Eye />}
            disabled={current.phase === "dry-running"}
          />
          <SubmitButton
            ctx={ctx}
            type="button"
            variant="destructive"
            label="Delete"
            hostCount={deletable ? current.okHostIds.length : ctx.hostCount}
            icon={<Trash2 />}
            disabled={!deletable}
            onClick={() => setConfirming(true)}
          />
          <span className="text-xs text-muted-foreground">
            {current.phase === "dry-running"
              ? "Dry run is running..."
              : deletable
                ? "Dry run done. Check the listing, then delete."
                : "Run a dry run first. Nothing is deleted before it."}
          </span>
        </div>
      </form>

      {showResult && view && <DryRunResult view={view} running={current.phase === "dry-running"} />}

      <TypeToConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title="Delete files on the hosts?"
        description={`This deletes student files on ${current.okHostIds.length} host(s). It can not be undone.`}
        phrase={ctx.classroom.name}
        confirmLabel="Delete"
        onConfirm={() => void doDelete()}
      />
    </div>
  );
}

function DryRunResult({ view, running }: { view: JobView; running: boolean }) {
  const hosts = [...view.hosts.values()].sort((a, b) =>
    a.hostname.localeCompare(b.hostname, undefined, { numeric: true }),
  );
  return (
    <div className="space-y-1 rounded-md border">
      <div className="border-b px-3 py-1.5 text-xs text-muted-foreground">
        Dry run result {running ? "(running)" : ""} · the listing shows at most 50 entries per host
      </div>
      <div className="max-h-72 divide-y overflow-auto">
        {hosts.map((h) => {
          const listing = parseCleanOutput(h.stdout);
          const n = listing.count;
          return (
            <details key={h.hostname} className="group px-3 py-1.5">
              <summary className="flex cursor-pointer items-center gap-2 text-sm">
                <span className="font-mono">{h.hostname}</span>
                <HostStateBadge state={h.state} />
                {h.state === JobHostState.OK ? (
                  <span className={cn("text-xs", n === 0 ? "text-muted-foreground" : "")}>
                    {n === 0
                      ? "nothing to delete"
                      : `${n} entr${n === 1 ? "y" : "ies"}${n > listing.entries.length ? ` (first ${listing.entries.length} shown)` : ""}`}
                  </span>
                ) : null}
                {h.error && <span className="truncate text-xs text-red-400">{h.error}</span>}
              </summary>
              <pre className="mt-1 max-h-48 overflow-auto font-mono text-xs whitespace-pre-wrap">
                {h.state === JobHostState.OK
                  ? [listing.header, ...listing.entries].filter(Boolean).join("\n") ||
                    "(nothing to delete)"
                  : h.stdout || h.stderr || "(no output)"}
              </pre>
            </details>
          );
        })}
      </div>
    </div>
  );
}
