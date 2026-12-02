import { useForm } from "@tanstack/react-form";
import { FolderOpen, Send, X } from "lucide-react";
import { useState } from "react";
import { FileBrowserDialog } from "@/components/FileBrowserDialog";
import { FormField } from "@/components/FormField";
import { OptionSelect, type OpCtx, SubmitButton } from "@/components/ops/shared";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { PushConflict, PushMode, PushOwner } from "@/gen/rcm/v1/jobs_pb";

type Owner = "target" | "manage" | "root";
type Mode = "preserve" | "read-only" | "private" | "custom";
type Conflict = "overwrite" | "skip" | "fail";

const owners = { target: PushOwner.TARGET, manage: PushOwner.MANAGE, root: PushOwner.ROOT };
const modes = {
  preserve: PushMode.PRESERVE,
  "read-only": PushMode.READ_ONLY,
  private: PushMode.PRIVATE,
  custom: PushMode.CUSTOM,
};
const conflicts = {
  overwrite: PushConflict.OVERWRITE,
  skip: PushConflict.SKIP,
  fail: PushConflict.FAIL,
};

export function PushForm({ ctx }: { ctx: OpCtx }) {
  const [browsing, setBrowsing] = useState(false);
  const form = useForm({
    defaultValues: {
      sources: [] as string[],
      dest: ctx.classroom.defaultDest,
      owner: "target" as Owner,
      group: "",
      mode: "preserve" as Mode,
      customMode: "",
      conflict: "overwrite" as Conflict,
    },
    onSubmit: async ({ value }) => {
      await ctx.start({
        kind: "push",
        params: {
          sources: value.sources,
          dest: value.dest.trim(),
          owner: owners[value.owner],
          group: value.group.trim(),
          mode: modes[value.mode],
          customMode: value.mode === "custom" ? value.customMode.trim() : "",
          conflict: conflicts[value.conflict],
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
        name="sources"
        validators={{
          onSubmit: ({ value }) => (value.length > 0 ? undefined : "Choose at least one item"),
        }}
      >
        {(f) => (
          <div className="sm:col-span-2">
            <FormField label="Sources" errors={f.state.meta.errors}>
              <div className="flex flex-wrap items-center gap-1.5">
                {f.state.value.map((p) => (
                  <span
                    key={p}
                    title={p}
                    className="inline-flex max-w-72 items-center gap-1 rounded-md border bg-muted/40 py-0.5 pr-1 pl-2 font-mono text-xs"
                  >
                    <span className="truncate">{p}</span>
                    <button
                      type="button"
                      aria-label={`Remove ${p}`}
                      className="rounded p-0.5 hover:bg-accent"
                      onClick={() => f.handleChange(f.state.value.filter((x) => x !== p))}
                    >
                      <X className="size-3" />
                    </button>
                  </span>
                ))}
                <Button type="button" size="sm" variant="outline" onClick={() => setBrowsing(true)}>
                  <FolderOpen /> Browse...
                </Button>
              </div>
            </FormField>
            <FileBrowserDialog
              open={browsing}
              onOpenChange={setBrowsing}
              initial={f.state.value}
              onPick={(p) => f.handleChange(p)}
            />
          </div>
        )}
      </form.Field>

      <form.Field name="dest">
        {(f) => (
          <FormField
            label="Destination"
            htmlFor="push-dest"
            hint="Placeholders: {home} home of the target user, {user} its name, {host} host name. Empty = classroom default."
          >
            <Input
              id="push-dest"
              className="font-mono"
              value={f.state.value}
              onChange={(e) => f.handleChange(e.target.value)}
            />
          </FormField>
        )}
      </form.Field>

      <form.Field name="owner">
        {(f) => (
          <FormField label="Owner" htmlFor="push-owner">
            <OptionSelect
              id="push-owner"
              value={f.state.value}
              onChange={f.handleChange}
              options={[
                { value: "target", label: "Target account" },
                { value: "manage", label: "Manage account" },
                { value: "root", label: "root" },
              ]}
            />
          </FormField>
        )}
      </form.Field>

      <form.Field name="group">
        {(f) => (
          <FormField label="Group" htmlFor="push-group" hint="Empty = primary group of the owner">
            <Input
              id="push-group"
              value={f.state.value}
              onChange={(e) => f.handleChange(e.target.value)}
            />
          </FormField>
        )}
      </form.Field>

      <form.Field name="mode">
        {(f) => (
          <FormField label="Mode" htmlFor="push-mode">
            <OptionSelect
              id="push-mode"
              value={f.state.value}
              onChange={f.handleChange}
              options={[
                { value: "preserve", label: "Preserve" },
                { value: "read-only", label: "Read only (u=rX,go=rX)" },
                { value: "private", label: "Private (u=rwX,go=)" },
                { value: "custom", label: "Custom (chmod symbolic)" },
              ]}
            />
          </FormField>
        )}
      </form.Field>

      <form.Subscribe selector={(s) => s.values.mode}>
        {(mode) =>
          mode === "custom" && (
            <form.Field
              name="customMode"
              validators={{ onSubmit: ({ value }) => (value.trim() ? undefined : "Required") }}
            >
              {(f) => (
                <FormField
                  label="Custom mode"
                  htmlFor="push-custom"
                  errors={f.state.meta.errors}
                  hint="For example u=rwX,g=rX,o="
                >
                  <Input
                    id="push-custom"
                    className="font-mono"
                    value={f.state.value}
                    onChange={(e) => f.handleChange(e.target.value)}
                  />
                </FormField>
              )}
            </form.Field>
          )
        }
      </form.Subscribe>

      <form.Field name="conflict">
        {(f) => (
          <FormField label="If a file exists" htmlFor="push-conflict">
            <OptionSelect
              id="push-conflict"
              value={f.state.value}
              onChange={f.handleChange}
              options={[
                { value: "overwrite", label: "Overwrite" },
                { value: "skip", label: "Skip" },
                { value: "fail", label: "Fail the host" },
              ]}
            />
          </FormField>
        )}
      </form.Field>

      <div className="sm:col-span-2">
        <SubmitButton ctx={ctx} label="Push" icon={<Send />} />
      </div>
    </form>
  );
}
