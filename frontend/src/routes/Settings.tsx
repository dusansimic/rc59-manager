import { useMutation, useQuery } from "@connectrpc/connect-query";
import { useForm } from "@tanstack/react-form";
import { format } from "date-fns";
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { Download, Upload } from "lucide-react";
import { useRef, useState } from "react";
import { toast } from "sonner";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { FormField } from "@/components/FormField";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import {
  type KnownHost,
  type Settings as SettingsMsg,
  SettingsService,
} from "@/gen/rcm/v1/settings_pb";
import { useInvalidateAll } from "@/hooks/useInvalidate";
import { errorMessage, toastError } from "@/lib/errors";

export function Settings() {
  const settings = useQuery(SettingsService.method.getSettings, {});
  return (
    <div className="max-w-4xl space-y-8">
      <h1 className="text-xl font-semibold">Settings</h1>
      <section className="space-y-3">
        <h2 className="text-sm font-medium text-muted-foreground">Jobs and connection</h2>
        {settings.error && (
          <p className="text-sm text-destructive">{errorMessage(settings.error)}</p>
        )}
        {settings.data?.settings && <SettingsForm settings={settings.data.settings} />}
      </section>
      <KnownHosts />
      <Database />
    </div>
  );
}

type NumKey =
  | "concurrency"
  | "sshTimeoutS"
  | "jobTimeoutS"
  | "execTimeoutS"
  | "idleLockMin"
  | "statusIntervalS"
  | "outputCapKb";

const numFields: { name: NumKey; label: string; hint: string; min: number; max: number }[] = [
  {
    name: "concurrency",
    label: "Parallel hosts",
    hint: "Hosts per job at the same time (max 32)",
    min: 1,
    max: 32,
  },
  { name: "sshTimeoutS", label: "SSH connect timeout (s)", hint: "", min: 1, max: 600 },
  {
    name: "jobTimeoutS",
    label: "Host timeout (s)",
    hint: "Time limit for one host in one job",
    min: 1,
    max: 86400,
  },
  {
    name: "execTimeoutS",
    label: "Run command timeout (s)",
    hint: "Default for the Run tab",
    min: 1,
    max: 86400,
  },
  {
    name: "idleLockMin",
    label: "Idle lock (min)",
    hint: "Passwords are wiped after this idle time",
    min: 1,
    max: 1440,
  },
  {
    name: "statusIntervalS",
    label: "Status interval (s)",
    hint: "How often hosts are probed",
    min: 1,
    max: 3600,
  },
  {
    name: "outputCapKb",
    label: "Output cap (KB)",
    hint: "Stored output per stream",
    min: 1,
    max: 10240,
  },
];

function SettingsForm({ settings }: { settings: SettingsMsg }) {
  const invalidate = useInvalidateAll();
  const update = useMutation(SettingsService.method.updateSettings);
  const form = useForm({
    defaultValues: {
      ...Object.fromEntries(numFields.map((f) => [f.name, String(settings[f.name])])),
      collectRoot: settings.collectRoot,
    } as Record<NumKey, string> & { collectRoot: string },
    onSubmit: async ({ value }) => {
      try {
        await update.mutateAsync({
          settings: {
            ...Object.fromEntries(numFields.map((f) => [f.name, Number(value[f.name])])),
            collectRoot: value.collectRoot.trim(),
          } as Omit<SettingsMsg, "$typeName">,
        });
        toast.success("Settings saved");
        await invalidate();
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
      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
        {numFields.map((nf) => (
          <form.Field
            key={nf.name}
            name={nf.name}
            validators={{
              onSubmit: ({ value }) => {
                const n = Number(value);
                return Number.isInteger(n) && n >= nf.min && n <= nf.max
                  ? undefined
                  : `${nf.min} to ${nf.max}`;
              },
            }}
          >
            {(f) => (
              <FormField
                label={nf.label}
                htmlFor={`s-${nf.name}`}
                hint={nf.hint}
                errors={f.state.meta.errors}
              >
                <Input
                  id={`s-${nf.name}`}
                  type="number"
                  value={f.state.value}
                  onChange={(e) => f.handleChange(e.target.value)}
                />
              </FormField>
            )}
          </form.Field>
        ))}
      </div>
      <form.Field
        name="collectRoot"
        validators={{ onSubmit: ({ value }) => (value.trim() ? undefined : "Required") }}
      >
        {(f) => (
          <FormField
            label="Collect folder"
            htmlFor="s-collect"
            hint="Local folder for collected files"
            errors={f.state.meta.errors}
          >
            <Input
              id="s-collect"
              className="font-mono"
              value={f.state.value}
              onChange={(e) => f.handleChange(e.target.value)}
            />
          </FormField>
        )}
      </form.Field>
      <div>
        <Button type="submit" size="sm" disabled={update.isPending}>
          Save settings
        </Button>
      </div>
    </form>
  );
}

function KnownHosts() {
  const { data, error } = useQuery(SettingsService.method.listKnownHosts, {});
  const invalidate = useInvalidateAll();
  const [forget, setForget] = useState<KnownHost | null>(null);
  const del = useMutation(SettingsService.method.forgetKnownHost, {
    onSuccess: () => {
      toast.success("Key forgotten. The next connection trusts the new key.");
      return invalidate();
    },
    onError: (e) => toastError(e, "Forget failed"),
  });
  return (
    <section className="space-y-3">
      <h2 className="text-sm font-medium text-muted-foreground">Known hosts</h2>
      {error && <p className="text-sm text-destructive">{errorMessage(error)}</p>}
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Endpoint</TableHead>
            <TableHead>Type</TableHead>
            <TableHead>Fingerprint</TableHead>
            <TableHead>Last seen</TableHead>
            <TableHead className="w-20" />
          </TableRow>
        </TableHeader>
        <TableBody>
          {data?.knownHosts.map((k) => (
            <TableRow key={k.endpoint}>
              <TableCell className="py-1 font-mono">{k.endpoint}</TableCell>
              <TableCell className="py-1">{k.keyType}</TableCell>
              <TableCell className="py-1 font-mono text-xs">{k.fingerprint}</TableCell>
              <TableCell className="py-1 text-muted-foreground">
                {k.lastSeen ? format(timestampDate(k.lastSeen), "yyyy-MM-dd HH:mm") : ""}
              </TableCell>
              <TableCell className="py-1 text-right">
                <Button size="xs" variant="outline" onClick={() => setForget(k)}>
                  Forget
                </Button>
              </TableCell>
            </TableRow>
          ))}
          {data && data.knownHosts.length === 0 && (
            <TableRow>
              <TableCell colSpan={5} className="text-center text-muted-foreground">
                No stored host keys. Keys are saved on the first connection (trust on first use).
              </TableCell>
            </TableRow>
          )}
        </TableBody>
      </Table>
      <ConfirmDialog
        open={forget !== null}
        onOpenChange={(o) => !o && setForget(null)}
        title={`Forget key of ${forget?.endpoint ?? ""}?`}
        description="Use this when the host was reinstalled. The next connection stores the new key without a check."
        confirmLabel="Forget"
        onConfirm={() => forget && del.mutate({ endpoint: forget.endpoint })}
      />
    </section>
  );
}

function Database() {
  const invalidate = useInvalidateAll();
  const input = useRef<HTMLInputElement>(null);
  const [busy, setBusy] = useState(false);
  const [file, setFile] = useState<File | null>(null);

  const doImport = async (f: File) => {
    setBusy(true);
    try {
      const body = new FormData();
      body.append("file", f);
      const res = await fetch("/api/db/import", { method: "POST", body });
      if (res.status === 404) throw new Error("Import is not available in this backend build.");
      if (!res.ok) throw new Error((await res.text()) || `HTTP ${res.status}`);
      toast.success("Database imported");
      await invalidate();
    } catch (e) {
      toastError(e, "Import failed");
    } finally {
      setBusy(false);
      setFile(null);
      if (input.current) input.current.value = "";
    }
  };

  return (
    <section className="space-y-3">
      <h2 className="text-sm font-medium text-muted-foreground">Database</h2>
      <p className="text-xs text-muted-foreground">
        The export has accounts, classrooms, hosts, layouts, settings and host keys. It has no
        passwords. Import replaces all current data.
      </p>
      <div className="flex items-center gap-2">
        <Button size="sm" variant="outline" asChild>
          <a href="/api/db/export" download>
            <Download /> Export
          </a>
        </Button>
        <input
          ref={input}
          type="file"
          accept=".db,.sqlite,application/octet-stream"
          className="hidden"
          onChange={(e) => setFile(e.target.files?.[0] ?? null)}
        />
        <Button size="sm" variant="outline" disabled={busy} onClick={() => input.current?.click()}>
          <Upload /> Import...
        </Button>
      </div>
      <ConfirmDialog
        open={file !== null}
        onOpenChange={(o) => {
          if (!o) {
            setFile(null);
            if (input.current) input.current.value = "";
          }
        }}
        title={`Import ${file?.name ?? "file"}?`}
        description="All current data is replaced."
        confirmLabel="Import"
        onConfirm={() => file && void doImport(file)}
      />
    </section>
  );
}
