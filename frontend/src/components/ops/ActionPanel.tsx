import { useQuery } from "@connectrpc/connect-query";
import { Lock, LockOpen } from "lucide-react";
import { useReducer, useState } from "react";
import { CleanForm } from "@/components/ops/CleanForm";
import { CollectForm } from "@/components/ops/CollectForm";
import { PushForm } from "@/components/ops/PushForm";
import { RunForm } from "@/components/ops/RunForm";
import { OptionSelect, type OpCtx } from "@/components/ops/shared";
import { VerifyForm } from "@/components/ops/VerifyForm";
import { Badge } from "@/components/ui/badge";
import { Label } from "@/components/ui/label";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { AccountRole, AccountService } from "@/gen/rcm/v1/accounts_pb";
import type { Classroom } from "@/gen/rcm/v1/classrooms_pb";
import { useSessionState } from "@/hooks/useSession";
import { cleanFlowReducer, initialCleanFlow } from "@/lib/cleanFlow";
import { toastError } from "@/lib/errors";
import type { JobView } from "@/lib/jobState";
import { type JobSpec, startJob } from "@/lib/startJob";
import { useUnlockStore } from "@/stores/unlock";

const NONE = "none";

/** Tabs Push / Collect / Run / Clean / Verify with the account selection. */
export function ActionPanel({
  classroom,
  hostIds,
  view,
  onStarted,
}: {
  classroom: Classroom;
  /** Selected hosts. */
  hostIds: bigint[];
  /** View of the active job of this classroom. */
  view: JobView | null;
  onStarted: (jobId: bigint) => void;
}) {
  const accounts = useQuery(AccountService.method.listAccounts, {});
  const session = useSessionState();
  const [manageSel, setManageSel] = useState<string | null>(null);
  const [targetSel, setTargetSel] = useState<string | null>(null);
  const [flow, dispatchClean] = useReducer(cleanFlowReducer, initialCleanFlow);

  const list = accounts.data?.accounts ?? [];
  const manageAccounts = list.filter((a) => a.role === AccountRole.MANAGE);
  const targetAccounts = list.filter((a) => a.role === AccountRole.TARGET);
  const manageId =
    manageSel !== null
      ? manageSel === NONE
        ? undefined
        : BigInt(manageSel)
      : classroom.manageAccountId;
  const targetId =
    targetSel !== null
      ? targetSel === NONE
        ? undefined
        : BigInt(targetSel)
      : classroom.targetAccountId;
  const unlocked = manageId !== undefined && session.byAccount.get(manageId)?.unlocked === true;

  const running = view !== null && !view.finished;
  const blocked = running
    ? "A job is running in this classroom."
    : manageId === undefined || targetId === undefined
      ? "Choose a manage account and a target account."
      : undefined;

  const start = async (spec: JobSpec, ids: bigint[] = hostIds) => {
    if (manageId === undefined || targetId === undefined) return null;
    try {
      const id = await startJob(
        {
          classroomId: classroom.id,
          hostIds: ids,
          manageAccountId: manageId,
          targetAccountId: targetId,
        },
        spec,
      );
      if (id !== null) onStarted(id);
      return id;
    } catch (e) {
      toastError(e, "Could not start the job");
      return null;
    }
  };

  const ctx: OpCtx = { classroom, hostCount: hostIds.length, blocked, start };
  const accountValue = (id: bigint | undefined) => (id === undefined ? NONE : id.toString());

  return (
    <div className="space-y-3 rounded-lg border p-3">
      <div className="flex flex-wrap items-end gap-3">
        <div className="grid gap-1">
          <Label htmlFor="op-manage" className="text-xs text-muted-foreground">
            Manage account
          </Label>
          <div className="flex items-center gap-2">
            <div className="w-48">
              <OptionSelect
                id="op-manage"
                value={accountValue(manageId)}
                onChange={setManageSel}
                options={[
                  { value: NONE, label: "(none)" },
                  ...manageAccounts.map((a) => ({
                    value: a.id.toString(),
                    label: `${a.label} (${a.username})`,
                  })),
                ]}
              />
            </div>
            {manageId !== undefined &&
              (unlocked ? (
                <Badge variant="secondary" className="gap-1 text-emerald-400">
                  <LockOpen className="size-3" /> unlocked
                </Badge>
              ) : (
                <button
                  type="button"
                  title="Click to unlock"
                  onClick={() => void useUnlockStore.getState().request(manageId)}
                >
                  <Badge variant="outline" className="gap-1 text-amber-400">
                    <Lock className="size-3" /> locked
                  </Badge>
                </button>
              ))}
          </div>
        </div>
        <div className="grid gap-1">
          <Label htmlFor="op-target" className="text-xs text-muted-foreground">
            Target account
          </Label>
          <div className="w-48">
            <OptionSelect
              id="op-target"
              value={accountValue(targetId)}
              onChange={setTargetSel}
              options={[
                { value: NONE, label: "(none)" },
                ...targetAccounts.map((a) => ({
                  value: a.id.toString(),
                  label: `${a.label} (${a.username})`,
                })),
              ]}
            />
          </div>
        </div>
        {blocked && <span className="pb-1.5 text-xs text-amber-400">{blocked}</span>}
      </div>

      <Tabs defaultValue="push">
        <TabsList>
          <TabsTrigger value="push">Push</TabsTrigger>
          <TabsTrigger value="collect">Collect</TabsTrigger>
          <TabsTrigger value="run">Run</TabsTrigger>
          <TabsTrigger value="clean">Clean</TabsTrigger>
          <TabsTrigger value="verify">Verify</TabsTrigger>
        </TabsList>
        {/* forceMount keeps the form values when the user changes the tab. */}
        <TabsContent value="push" forceMount className="data-[state=inactive]:hidden">
          <PushForm ctx={ctx} key={`${classroom.id}:${classroom.defaultDest}`} />
        </TabsContent>
        <TabsContent value="collect" forceMount className="data-[state=inactive]:hidden">
          <CollectForm ctx={ctx} key={`${classroom.id}:${classroom.defaultDest}`} />
        </TabsContent>
        <TabsContent value="run" forceMount className="data-[state=inactive]:hidden">
          <RunForm ctx={ctx} />
        </TabsContent>
        <TabsContent value="clean" forceMount className="data-[state=inactive]:hidden">
          <CleanForm
            ctx={ctx}
            flow={flow}
            dispatch={dispatchClean}
            view={view}
            hostIds={hostIds}
            manageId={manageId}
            targetId={targetId}
          />
        </TabsContent>
        <TabsContent value="verify" forceMount className="data-[state=inactive]:hidden">
          <VerifyForm ctx={ctx} />
        </TabsContent>
      </Tabs>
    </div>
  );
}
