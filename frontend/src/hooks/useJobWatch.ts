import { useEffect, useState } from "react";
import type { WatchJobResponse } from "@/gen/rcm/v1/jobs_pb";
import { jobClient } from "@/lib/clients";
import { applyMessage, type JobView, viewFromJob } from "@/lib/jobState";
import { consume } from "@/lib/stream";

/**
 * Follow one job with WatchJob. The view is null until the snapshot arrives.
 * When the job ends, the final job (with full output) is loaded with GetJob.
 * A broken stream is opened again while the job runs.
 */
export function useJobWatch(jobId: bigint | undefined): JobView | null {
  const [view, setView] = useState<JobView | null>(null);
  useEffect(() => {
    if (jobId === undefined) return;
    const ac = new AbortController();
    let finishMsg: WatchJobResponse | undefined;
    void (async () => {
      await consume(
        (signal) => jobClient.watchJob({ jobId }, { signal }),
        (m) => {
          // The finish is applied together with the final job, so the output is complete.
          if (m.message.case === "jobFinished") {
            finishMsg = m;
            return;
          }
          setView((v) => applyMessage(v?.jobId === jobId ? v : null, jobId, m));
        },
        ac.signal,
        { retry: () => finishMsg === undefined, delayMs: 1500 },
      );
      if (ac.signal.aborted) return;
      try {
        const r = await jobClient.getJob({ jobId });
        if (r.job && !ac.signal.aborted) setView(viewFromJob(r.job));
      } catch {
        const fm = finishMsg;
        if (fm) setView((v) => applyMessage(v?.jobId === jobId ? v : null, jobId, fm));
      }
    })();
    return () => ac.abort();
  }, [jobId]);
  return view && view.jobId === jobId ? view : null;
}
