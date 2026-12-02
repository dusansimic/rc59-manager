// State machine of the Clean tab. The real delete is only possible after a dry run
// of the same parameters. Any change of the parameters or the host selection drops the dry run.

export type CleanPhase = "idle" | "dry-running" | "dry-done" | "deleting";

export interface CleanFlow {
  phase: CleanPhase;
  /** Key of the parameters (path, mode, accounts, hosts) the dry run was started with. */
  key: string | null;
  dryJobId: bigint | null;
  /** Hosts that finished the dry run OK. The delete only runs on these hosts. */
  okHostIds: bigint[];
}

export const initialCleanFlow: CleanFlow = {
  phase: "idle",
  key: null,
  dryJobId: null,
  okHostIds: [],
};

export type CleanAction =
  | { type: "start-dry"; key: string; jobId: bigint }
  | { type: "edit"; key: string }
  | { type: "settle"; jobId: bigint; ok: boolean; okHostIds: bigint[] }
  | { type: "start-delete"; key: string }
  | { type: "reset" };

export function cleanFlowReducer(s: CleanFlow, a: CleanAction): CleanFlow {
  switch (a.type) {
    case "start-dry":
      return { phase: "dry-running", key: a.key, dryJobId: a.jobId, okHostIds: [] };
    case "edit":
      // Only the same parameters keep the dry run.
      return s.phase !== "idle" && a.key !== s.key ? initialCleanFlow : s;
    case "settle":
      if (s.phase !== "dry-running" || s.dryJobId !== a.jobId) return s;
      return a.ok && a.okHostIds.length > 0
        ? { ...s, phase: "dry-done", okHostIds: a.okHostIds }
        : initialCleanFlow;
    case "start-delete":
      return canDelete(s, a.key) ? { ...s, phase: "deleting" } : s;
    case "reset":
      return initialCleanFlow;
  }
}

/** The delete button is enabled only after a finished dry run with the same parameters. */
export function canDelete(s: CleanFlow, currentKey: string): boolean {
  return s.phase === "dry-done" && s.key === currentKey && s.okHostIds.length > 0;
}

/** Key of the clean parameters. The host ids are sorted, so the order does not matter. */
export function cleanKey(p: {
  path: string;
  mode: string;
  manageId?: bigint;
  targetId?: bigint;
  hostIds: readonly bigint[];
}): string {
  const ids = [...p.hostIds].sort((a, b) => (a < b ? -1 : a > b ? 1 : 0));
  return JSON.stringify([
    p.path.trim(),
    p.mode,
    p.manageId?.toString() ?? "",
    p.targetId?.toString() ?? "",
    ids.map(String),
  ]);
}

/** Apply the result of a finished dry run job to the flow (nothing when it is not finished). */
export function settleFlow(
  s: CleanFlow,
  finished: { jobId: bigint; ok: boolean; okHostIds: bigint[] } | null,
): CleanFlow {
  return finished ? cleanFlowReducer(s, { type: "settle", ...finished }) : s;
}
