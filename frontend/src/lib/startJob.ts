import type { MessageInitShape } from "@bufbuild/protobuf";
import {
  type CleanParamsSchema,
  type CollectParamsSchema,
  type ExecParamsSchema,
  type JobParams,
  type PushParamsSchema,
} from "@/gen/rcm/v1/jobs_pb";
import { jobClient } from "@/lib/clients";
import { isLockedError } from "@/lib/errors";
import { useUnlockStore } from "@/stores/unlock";

export type JobSpec =
  | { kind: "push"; params: MessageInitShape<typeof PushParamsSchema> }
  | { kind: "collect"; params: MessageInitShape<typeof CollectParamsSchema> }
  | { kind: "exec"; params: MessageInitShape<typeof ExecParamsSchema> }
  | { kind: "clean"; params: MessageInitShape<typeof CleanParamsSchema> }
  | { kind: "verify" };

export interface StartBase {
  classroomId: bigint;
  hostIds: bigint[];
  manageAccountId: bigint;
  targetAccountId: bigint;
}

function call(base: StartBase, spec: JobSpec): Promise<bigint> {
  switch (spec.kind) {
    case "push":
      return jobClient.startPush({ ...base, params: spec.params }).then((r) => r.jobId);
    case "collect":
      return jobClient.startCollect({ ...base, params: spec.params }).then((r) => r.jobId);
    case "exec":
      return jobClient.startExec({ ...base, params: spec.params }).then((r) => r.jobId);
    case "clean":
      return jobClient.startClean({ ...base, params: spec.params }).then((r) => r.jobId);
    case "verify":
      return jobClient.startVerify({ ...base, params: {} }).then((r) => r.jobId);
  }
}

/**
 * Start a job. When the manage account is locked, the unlock dialog opens and the start is tried again.
 * Returns null when the user cancels the unlock dialog.
 */
export async function startJob(base: StartBase, spec: JobSpec): Promise<bigint | null> {
  try {
    return await call(base, spec);
  } catch (e) {
    if (!isLockedError(e)) throw e;
    const ok = await useUnlockStore.getState().request(base.manageAccountId);
    return ok ? await call(base, spec) : null;
  }
}

/** The same kind and parameters as a stored job. Used by "Retry failed hosts". */
export function specFromParams(p: JobParams | undefined): JobSpec | null {
  const m = p?.params;
  switch (m?.case) {
    case "push":
      return { kind: "push", params: m.value };
    case "collect":
      return { kind: "collect", params: m.value };
    case "exec":
      return { kind: "exec", params: m.value };
    case "clean":
      return { kind: "clean", params: m.value };
    case "verify":
      return { kind: "verify" };
    default:
      return null;
  }
}
