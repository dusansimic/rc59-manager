import { useMutation } from "@connectrpc/connect-query";
import { useForm } from "@tanstack/react-form";
import { Button } from "@/components/ui/button";
import { DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { ClassroomService, type Host } from "@/gen/rcm/v1/classrooms_pb";
import { useInvalidateAll } from "@/hooks/useInvalidate";
import { toastError } from "@/lib/errors";
import { FormField } from "./FormField";

export const HOSTNAME_RE = /^[a-zA-Z0-9]([a-zA-Z0-9.-]{0,252})$/;

/** Add (no host) or edit one host. */
export function HostForm({
  classroomId,
  host,
  onDone,
}: {
  classroomId: bigint;
  host?: Host;
  onDone: () => void;
}) {
  const invalidate = useInvalidateAll();
  const create = useMutation(ClassroomService.method.createHost);
  const update = useMutation(ClassroomService.method.updateHost);
  const form = useForm({
    defaultValues: {
      hostname: host?.hostname ?? "",
      address: host?.address ?? "",
      port: String(host?.port ?? 22),
      label: host?.label ?? "",
      enabled: host?.enabled ?? true,
    },
    onSubmit: async ({ value }) => {
      const body = {
        hostname: value.hostname.trim(),
        address: value.address.trim() || undefined,
        port: Number(value.port),
        label: value.label.trim() || undefined,
        enabled: value.enabled,
      };
      try {
        if (host) await update.mutateAsync({ id: host.id, ...body });
        else await create.mutateAsync({ classroomId, ...body });
        await invalidate();
        onDone();
      } catch (e) {
        toastError(e, "Save failed");
      }
    },
  });
  return (
    <form
      className="grid gap-3"
      onSubmit={(e) => {
        e.preventDefault();
        void form.handleSubmit();
      }}
    >
      <DialogHeader>
        <DialogTitle>{host ? "Edit host" : "Add host"}</DialogTitle>
      </DialogHeader>
      <form.Field
        name="hostname"
        validators={{
          onSubmit: ({ value }) =>
            HOSTNAME_RE.test(value.trim()) ? undefined : "Letters, digits, dots and dashes only",
        }}
      >
        {(f) => (
          <FormField label="Hostname" htmlFor="h-name" errors={f.state.meta.errors}>
            <Input
              id="h-name"
              autoFocus
              className="font-mono"
              value={f.state.value}
              onChange={(e) => f.handleChange(e.target.value)}
            />
          </FormField>
        )}
      </form.Field>
      <div className="grid grid-cols-[1fr_6rem] gap-3">
        <form.Field name="address">
          {(f) => (
            <FormField
              label="Address"
              htmlFor="h-addr"
              hint="Optional. IP or name, when the hostname does not resolve."
            >
              <Input
                id="h-addr"
                className="font-mono"
                value={f.state.value}
                onChange={(e) => f.handleChange(e.target.value)}
              />
            </FormField>
          )}
        </form.Field>
        <form.Field
          name="port"
          validators={{
            onSubmit: ({ value }) => {
              const n = Number(value);
              return Number.isInteger(n) && n >= 1 && n <= 65535 ? undefined : "1 to 65535";
            },
          }}
        >
          {(f) => (
            <FormField label="Port" htmlFor="h-port" errors={f.state.meta.errors}>
              <Input
                id="h-port"
                type="number"
                value={f.state.value}
                onChange={(e) => f.handleChange(e.target.value)}
              />
            </FormField>
          )}
        </form.Field>
      </div>
      <form.Field name="label">
        {(f) => (
          <FormField label="Label" htmlFor="h-label">
            <Input
              id="h-label"
              value={f.state.value}
              onChange={(e) => f.handleChange(e.target.value)}
            />
          </FormField>
        )}
      </form.Field>
      <form.Field name="enabled">
        {(f) => (
          <label className="flex items-center gap-2 text-sm">
            <Switch checked={f.state.value} onCheckedChange={f.handleChange} /> Enabled
          </label>
        )}
      </form.Field>
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          Cancel
        </Button>
        <Button type="submit">Save</Button>
      </DialogFooter>
    </form>
  );
}
