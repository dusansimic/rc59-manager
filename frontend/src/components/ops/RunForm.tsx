import { useForm } from "@tanstack/react-form";
import { Play } from "lucide-react";
import { useState } from "react";
import { FormField } from "@/components/FormField";
import { OptionSelect, type OpCtx, SubmitButton } from "@/components/ops/shared";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { ExecRunAs } from "@/gen/rcm/v1/jobs_pb";
import { loadHistory, pushHistory, saveHistory } from "@/lib/history";

type RunAs = "manage" | "root" | "target";
const runAs = { manage: ExecRunAs.MANAGE, root: ExecRunAs.ROOT, target: ExecRunAs.TARGET };

export function RunForm({ ctx }: { ctx: OpCtx }) {
  const [history, setHistory] = useState(loadHistory);
  const form = useForm({
    defaultValues: { command: "", runAs: "manage" as RunAs, timeout: "" },
    onSubmit: async ({ value }) => {
      const h = pushHistory(history, value.command);
      setHistory(h);
      saveHistory(h);
      await ctx.start({
        kind: "exec",
        params: {
          command: value.command,
          runAs: runAs[value.runAs],
          timeoutS: value.timeout.trim() ? Number(value.timeout) : 0,
        },
      });
    },
  });
  return (
    <form
      className="grid gap-3 sm:grid-cols-2"
      onSubmit={(e) => {
        e.preventDefault();
        void form.handleSubmit();
      }}
    >
      <form.Field
        name="command"
        validators={{ onSubmit: ({ value }) => (value.trim() ? undefined : "Required") }}
      >
        {(f) => (
          <div className="sm:col-span-2">
            <FormField label="Command" htmlFor="run-cmd" errors={f.state.meta.errors}>
              <Textarea
                id="run-cmd"
                rows={3}
                className="font-mono"
                placeholder="whoami"
                value={f.state.value}
                onChange={(e) => f.handleChange(e.target.value)}
              />
            </FormField>
            {history.length > 0 && (
              <div className="mt-2 space-y-1">
                <div className="text-xs text-muted-foreground">Recent commands</div>
                <div className="flex max-h-20 flex-wrap gap-1 overflow-auto">
                  {history.map((c) => (
                    <button
                      key={c}
                      type="button"
                      title={c}
                      className="max-w-56 truncate rounded-md border px-2 py-0.5 font-mono text-xs hover:bg-accent"
                      onClick={() => f.handleChange(c)}
                    >
                      {c}
                    </button>
                  ))}
                </div>
              </div>
            )}
          </div>
        )}
      </form.Field>
      <form.Field name="runAs">
        {(f) => (
          <FormField label="Run as" htmlFor="run-as">
            <OptionSelect
              id="run-as"
              value={f.state.value}
              onChange={f.handleChange}
              options={[
                { value: "manage", label: "Manage account" },
                { value: "root", label: "root (sudo)" },
                { value: "target", label: "Target account (sudo -u)" },
              ]}
            />
          </FormField>
        )}
      </form.Field>
      <form.Field
        name="timeout"
        validators={{
          onSubmit: ({ value }) => {
            if (!value.trim()) return undefined;
            const n = Number(value);
            return Number.isInteger(n) && n >= 1 ? undefined : "A whole number of seconds";
          },
        }}
      >
        {(f) => (
          <FormField
            label="Timeout (seconds)"
            htmlFor="run-timeout"
            errors={f.state.meta.errors}
            hint="Empty = default from Settings"
          >
            <Input
              id="run-timeout"
              type="number"
              min={1}
              value={f.state.value}
              onChange={(e) => f.handleChange(e.target.value)}
            />
          </FormField>
        )}
      </form.Field>
      <div className="sm:col-span-2">
        <SubmitButton ctx={ctx} label="Run" icon={<Play />} />
      </div>
    </form>
  );
}
