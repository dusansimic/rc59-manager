import { useMutation, useQuery } from "@connectrpc/connect-query";
import { useForm, useStore } from "@tanstack/react-form";
import { toast } from "sonner";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { ClassroomService } from "@/gen/rcm/v1/classrooms_pb";
import { useDebounced } from "@/hooks/useDebounced";
import { useInvalidateAll } from "@/hooks/useInvalidate";
import { errorMessage, toastError } from "@/lib/errors";
import { FormField } from "./FormField";

type Mode = "sequence" | "rowcol";

const int = (s: string) => (s.trim() !== "" && Number.isInteger(Number(s)) ? Number(s) : NaN);

interface Values {
  mode: Mode;
  prefix: string;
  from: string;
  to: string;
  pad: string;
  rowFrom: string;
  rowTo: string;
  colFrom: string;
  colTo: string;
}

/** Returns the request mode, or an error text when the values are not valid. */
function toMode(v: Values) {
  if (!v.prefix.trim()) return "Prefix is required";
  if (v.mode === "sequence") {
    const from = int(v.from);
    const to = int(v.to);
    const pad = int(v.pad);
    if ([from, to, pad].some(Number.isNaN) || from < 0)
      return "From, to and pad must be whole numbers";
    if (to < from) return "To must not be less than from";
    if (to - from >= 1000) return "At most 1000 hosts";
    if (pad < 0 || pad > 9) return "Pad is 0 to 9";
    return { case: "sequence" as const, value: { prefix: v.prefix.trim(), from, to, pad } };
  }
  const rf = int(v.rowFrom);
  const rt = int(v.rowTo);
  const cf = int(v.colFrom);
  const ct = int(v.colTo);
  if ([rf, rt, cf, ct].some(Number.isNaN)) return "Rows and columns must be whole numbers";
  if ([rf, rt, cf, ct].some((n) => n < 0 || n > 9)) return "Rows and columns are 0 to 9";
  if (rt < rf || ct < cf) return "End must not be less than start";
  return {
    case: "rowCol" as const,
    value: { prefix: v.prefix.trim(), rowFrom: rf, rowTo: rt, colFrom: cf, colTo: ct },
  };
}

export function GeneratorForm({
  classroomId,
  onDone,
}: {
  classroomId: bigint;
  onDone: () => void;
}) {
  const invalidate = useInvalidateAll();
  const generate = useMutation(ClassroomService.method.generateHosts);
  const form = useForm({
    defaultValues: {
      mode: "rowcol",
      prefix: "rc1",
      from: "1",
      to: "30",
      pad: "2",
      rowFrom: "1",
      rowTo: "5",
      colFrom: "1",
      colTo: "6",
    } as Values,
    onSubmit: async ({ value }) => {
      const mode = toMode(value);
      if (typeof mode === "string") return toast.error(mode);
      try {
        const res = await generate.mutateAsync({ classroomId, preview: false, mode });
        toast.success(`Created ${res.created} hosts, skipped ${res.skipped}`);
        await invalidate();
        onDone();
      } catch (e) {
        toastError(e, "Generate failed");
      }
    },
  });
  const values = useStore(form.store, (s) => s.values);
  const mode = toMode(values);
  const debounced = useDebounced(mode, 300);
  const valid = typeof mode !== "string";
  const preview = useQuery(
    ClassroomService.method.generateHosts,
    {
      classroomId,
      preview: true,
      mode: typeof debounced === "string" ? { case: undefined } : debounced,
    },
    { enabled: typeof debounced !== "string" },
  );
  const rows = preview.data?.hosts ?? [];
  const fresh = rows.filter((h) => !h.exists).length;

  const num = (name: keyof Values, label: string, w = "") => (
    <form.Field name={name}>
      {(f) => (
        <FormField label={label} htmlFor={`g-${name}`}>
          <Input
            id={`g-${name}`}
            inputMode="numeric"
            className={w}
            value={f.state.value}
            onChange={(e) => f.handleChange(e.target.value)}
          />
        </FormField>
      )}
    </form.Field>
  );

  return (
    <form
      className="grid gap-3"
      onSubmit={(e) => {
        e.preventDefault();
        void form.handleSubmit();
      }}
    >
      <DialogHeader>
        <DialogTitle>Generate hosts</DialogTitle>
        <DialogDescription>Existing hostnames are skipped.</DialogDescription>
      </DialogHeader>
      <Tabs value={values.mode} onValueChange={(m) => form.setFieldValue("mode", m as Mode)}>
        <TabsList>
          <TabsTrigger value="rowcol">Row / column</TabsTrigger>
          <TabsTrigger value="sequence">Sequence</TabsTrigger>
        </TabsList>
        <form.Field name="prefix">
          {(f) => (
            <div className="mt-3">
              <FormField label="Prefix" htmlFor="g-prefix">
                <Input
                  id="g-prefix"
                  className="font-mono"
                  value={f.state.value}
                  onChange={(e) => f.handleChange(e.target.value)}
                />
              </FormField>
            </div>
          )}
        </form.Field>
        <TabsContent value="rowcol" className="mt-3 grid gap-2">
          <p className="text-xs text-muted-foreground">
            Hostname is prefix + row + column (digits 0 to 9). Hosts are placed on the grid: the
            first row and column start at the top left.
          </p>
          <div className="grid grid-cols-4 gap-3">
            {num("rowFrom", "Row from")}
            {num("rowTo", "Row to")}
            {num("colFrom", "Col from")}
            {num("colTo", "Col to")}
          </div>
        </TabsContent>
        <TabsContent value="sequence" className="mt-3 grid gap-2">
          <p className="text-xs text-muted-foreground">
            Hostname is prefix + number, padded with zeros. Hosts are not placed on the grid.
          </p>
          <div className="grid grid-cols-3 gap-3">
            {num("from", "From")}
            {num("to", "To")}
            {num("pad", "Pad")}
          </div>
        </TabsContent>
      </Tabs>
      <div className="rounded-md border">
        <div className="flex items-center justify-between border-b px-3 py-1.5 text-xs text-muted-foreground">
          <span>Preview</span>
          <span>{valid ? `${fresh} new, ${rows.length - fresh} existing` : ""}</span>
        </div>
        <div className="max-h-56 overflow-auto">
          {typeof mode === "string" && <p className="p-3 text-xs text-destructive">{mode}</p>}
          {valid && preview.error && (
            <p className="p-3 text-xs text-destructive">{errorMessage(preview.error)}</p>
          )}
          {valid && !preview.error && (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Hostname</TableHead>
                  <TableHead>Grid cell</TableHead>
                  <TableHead />
                </TableRow>
              </TableHeader>
              <TableBody>
                {rows.map((h) => (
                  <TableRow key={h.hostname} className={h.exists ? "opacity-50" : ""}>
                    <TableCell className="py-1 font-mono">{h.hostname}</TableCell>
                    <TableCell className="py-1 text-muted-foreground">
                      {h.row !== undefined && h.col !== undefined
                        ? `row ${h.row + 1}, col ${h.col + 1}`
                        : "unplaced"}
                    </TableCell>
                    <TableCell className="py-1 text-right">
                      {h.exists && <Badge variant="outline">exists</Badge>}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </div>
      </div>
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          Cancel
        </Button>
        <Button
          type="submit"
          disabled={!valid || fresh === 0 || generate.isPending || !!preview.error}
        >
          Create {valid ? fresh : 0} hosts
        </Button>
      </DialogFooter>
    </form>
  );
}
