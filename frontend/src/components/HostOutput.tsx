import { useMutation } from "@connectrpc/connect-query";
import { KeyRound } from "lucide-react";
import { toast } from "sonner";
import { ErrorText, HostStateBadge } from "@/components/JobBadges";
import { Button } from "@/components/ui/button";
import { SettingsService } from "@/gen/rcm/v1/settings_pb";
import { toastError } from "@/lib/errors";
import { describeError, toneClass } from "@/lib/jobErrors";
import type { HostRun } from "@/lib/jobState";
import { cn } from "@/lib/utils";

export function OutputBlock({ label, text, tone }: { label: string; text: string; tone?: "err" }) {
  if (!text) return null;
  return (
    <div className="space-y-1">
      <div className="text-xs text-muted-foreground">{label}</div>
      <pre
        className={cn(
          "max-h-72 overflow-auto rounded-md border bg-muted/30 p-2 font-mono text-xs break-words whitespace-pre-wrap",
          tone === "err" && "text-red-300",
        )}
      >
        {text}
      </pre>
    </div>
  );
}

export function formatBytes(n: bigint | number): string {
  const v = Number(n);
  if (v < 1024) return `${v} B`;
  if (v < 1024 * 1024) return `${(v / 1024).toFixed(1)} KB`;
  if (v < 1024 * 1024 * 1024) return `${(v / 1024 / 1024).toFixed(1)} MB`;
  return `${(v / 1024 / 1024 / 1024).toFixed(2)} GB`;
}

export function durationText(run: HostRun): string {
  if (!run.startedAt || !run.finishedAt) return "";
  const s = (run.finishedAt.getTime() - run.startedAt.getTime()) / 1000;
  return s < 10 ? `${s.toFixed(1)} s` : `${Math.round(s)} s`;
}

/**
 * Output of one host: state, error text, stdout and stderr.
 * endpoint ("addr:port") enables the "Trust new key" button for HOST_KEY_CHANGED.
 */
export function HostOutput({ run, endpoint }: { run: HostRun; endpoint?: string }) {
  const forget = useMutation(SettingsService.method.forgetKnownHost, {
    onSuccess: () => toast.success("Old key removed. Start the job again to save the new key."),
    onError: (e) => toastError(e, "Could not forget the key"),
  });
  const info = run.errorCode ? describeError(run.errorCode) : null;
  const dur = durationText(run);
  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-2">
        <HostStateBadge state={run.state} />
        <ErrorText code={run.errorCode} />
        {run.exitCode !== undefined && (
          <span className="text-xs text-muted-foreground">exit {run.exitCode}</span>
        )}
        {run.bytes > 0n && (
          <span className="text-xs text-muted-foreground">{formatBytes(run.bytes)}</span>
        )}
        {dur && <span className="text-xs text-muted-foreground">{dur}</span>}
      </div>
      {info && <p className={cn("text-sm", toneClass[info.tone])}>{info.hint}</p>}
      {(run.error || run.message) && (
        <p className="text-sm break-words">{run.error || run.message}</p>
      )}
      {run.errorCode === "HOST_KEY_CHANGED" && endpoint && (
        <Button
          size="sm"
          variant="outline"
          disabled={forget.isPending}
          onClick={() => forget.mutate({ endpoint })}
        >
          <KeyRound /> Trust new key
        </Button>
      )}
      <OutputBlock label="stdout" text={run.stdout} />
      <OutputBlock label="stderr" text={run.stderr} tone="err" />
      {!run.stdout && !run.stderr && !run.error && !run.message && (
        <p className="text-sm text-muted-foreground">No output.</p>
      )}
    </div>
  );
}
