import { useForm } from "@tanstack/react-form";
import { Download } from "lucide-react";
import { FormField } from "@/components/FormField";
import { type OpCtx, SubmitButton } from "@/components/ops/shared";
import { Input } from "@/components/ui/input";

export function CollectForm({ ctx }: { ctx: OpCtx }) {
  const form = useForm({
    defaultValues: { source: ctx.classroom.defaultDest, maxMb: "500" },
    onSubmit: async ({ value }) => {
      await ctx.start({
        kind: "collect",
        params: { source: value.source.trim(), maxMb: Number(value.maxMb) },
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
        name="source"
        validators={{ onSubmit: ({ value }) => (value.trim() ? undefined : "Required") }}
      >
        {(f) => (
          <FormField
            label="Source path on the hosts"
            htmlFor="col-src"
            errors={f.state.meta.errors}
            hint="Placeholders: {home}, {user}, {host}. Example: {home}/Desktop/exam"
          >
            <Input
              id="col-src"
              className="font-mono"
              value={f.state.value}
              onChange={(e) => f.handleChange(e.target.value)}
            />
          </FormField>
        )}
      </form.Field>
      <form.Field
        name="maxMb"
        validators={{
          onSubmit: ({ value }) => {
            const n = Number(value);
            return Number.isInteger(n) && n >= 1 ? undefined : "A whole number, 1 or more";
          },
        }}
      >
        {(f) => (
          <FormField
            label="Max size per host (MB)"
            htmlFor="col-max"
            errors={f.state.meta.errors}
            hint="A host with more data fails with Too large."
          >
            <Input
              id="col-max"
              type="number"
              min={1}
              value={f.state.value}
              onChange={(e) => f.handleChange(e.target.value)}
            />
          </FormField>
        )}
      </form.Field>
      <div className="sm:col-span-2">
        <SubmitButton ctx={ctx} label="Collect" icon={<Download />} />
      </div>
    </form>
  );
}
