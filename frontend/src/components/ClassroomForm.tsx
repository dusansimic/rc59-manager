import { useMutation, useQuery } from "@connectrpc/connect-query";
import { useForm } from "@tanstack/react-form";
import { Button } from "@/components/ui/button";
import { DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { AccountRole, AccountService } from "@/gen/rcm/v1/accounts_pb";
import { type Classroom, ClassroomService } from "@/gen/rcm/v1/classrooms_pb";
import { useInvalidateAll } from "@/hooks/useInvalidate";
import { toastError } from "@/lib/errors";
import { FormField } from "./FormField";

const NONE = "none";

function AccountSelect({
  id,
  value,
  onChange,
  role,
}: {
  id: string;
  value: string;
  onChange: (v: string) => void;
  role: AccountRole;
}) {
  const { data } = useQuery(AccountService.method.listAccounts, {});
  const list = (data?.accounts ?? []).filter((a) => a.role === role);
  return (
    <Select value={value} onValueChange={onChange}>
      <SelectTrigger id={id} className="w-full">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value={NONE}>(none)</SelectItem>
        {list.map((a) => (
          <SelectItem key={a.id.toString()} value={a.id.toString()}>
            {a.label} ({a.username})
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

const toId = (v: string) => (v === NONE ? undefined : BigInt(v));

/** Create (no classroom) or edit (with classroom) form. Grid size is only set on create. */
export function ClassroomForm({
  classroom,
  onDone,
  extraActions,
}: {
  classroom?: Classroom;
  onDone: (saved?: Classroom) => void;
  extraActions?: React.ReactNode;
}) {
  const invalidate = useInvalidateAll();
  const create = useMutation(ClassroomService.method.createClassroom);
  const update = useMutation(ClassroomService.method.updateClassroom);
  const form = useForm({
    defaultValues: {
      name: classroom?.name ?? "",
      rows: String(classroom?.gridRows ?? 6),
      cols: String(classroom?.gridCols ?? 6),
      manage: classroom?.manageAccountId?.toString() ?? NONE,
      target: classroom?.targetAccountId?.toString() ?? NONE,
      dest: classroom?.defaultDest ?? "{home}/Desktop",
    },
    onSubmit: async ({ value }) => {
      try {
        const common = {
          name: value.name.trim(),
          manageAccountId: toId(value.manage),
          targetAccountId: toId(value.target),
          defaultDest: value.dest.trim(),
        };
        const res = classroom
          ? await update.mutateAsync({ id: classroom.id, ...common })
          : await create.mutateAsync({
              ...common,
              gridRows: Number(value.rows),
              gridCols: Number(value.cols),
            });
        await invalidate();
        onDone(res.classroom);
      } catch (e) {
        toastError(e, "Save failed");
      }
    },
  });
  const size = ({ value }: { value: string }) => {
    const n = Number(value);
    return Number.isInteger(n) && n >= 1 && n <= 30 ? undefined : "1 to 30";
  };

  return (
    <form
      className="grid gap-3"
      onSubmit={(e) => {
        e.preventDefault();
        void form.handleSubmit();
      }}
    >
      <DialogHeader>
        <DialogTitle>{classroom ? "Edit classroom" : "New classroom"}</DialogTitle>
      </DialogHeader>
      <form.Field
        name="name"
        validators={{ onSubmit: ({ value }) => (value.trim() ? undefined : "Required") }}
      >
        {(f) => (
          <FormField label="Name" htmlFor="cr-name" errors={f.state.meta.errors}>
            <Input
              id="cr-name"
              autoFocus
              value={f.state.value}
              onChange={(e) => f.handleChange(e.target.value)}
            />
          </FormField>
        )}
      </form.Field>
      {!classroom && (
        <div className="grid grid-cols-2 gap-3">
          <form.Field name="rows" validators={{ onSubmit: size }}>
            {(f) => (
              <FormField label="Rows" htmlFor="cr-rows" errors={f.state.meta.errors}>
                <Input
                  id="cr-rows"
                  type="number"
                  min={1}
                  max={30}
                  value={f.state.value}
                  onChange={(e) => f.handleChange(e.target.value)}
                />
              </FormField>
            )}
          </form.Field>
          <form.Field name="cols" validators={{ onSubmit: size }}>
            {(f) => (
              <FormField label="Columns" htmlFor="cr-cols" errors={f.state.meta.errors}>
                <Input
                  id="cr-cols"
                  type="number"
                  min={1}
                  max={30}
                  value={f.state.value}
                  onChange={(e) => f.handleChange(e.target.value)}
                />
              </FormField>
            )}
          </form.Field>
        </div>
      )}
      <form.Field name="manage">
        {(f) => (
          <FormField label="Manage account (teacher)" htmlFor="cr-manage">
            <AccountSelect
              id="cr-manage"
              role={AccountRole.MANAGE}
              value={f.state.value}
              onChange={f.handleChange}
            />
          </FormField>
        )}
      </form.Field>
      <form.Field name="target">
        {(f) => (
          <FormField label="Target account (student)" htmlFor="cr-target">
            <AccountSelect
              id="cr-target"
              role={AccountRole.TARGET}
              value={f.state.value}
              onChange={f.handleChange}
            />
          </FormField>
        )}
      </form.Field>
      <form.Field name="dest">
        {(f) => (
          <FormField
            label="Default destination"
            htmlFor="cr-dest"
            hint="Supports {home}, {user}, {host}."
          >
            <Input
              id="cr-dest"
              className="font-mono"
              value={f.state.value}
              onChange={(e) => f.handleChange(e.target.value)}
            />
          </FormField>
        )}
      </form.Field>
      <DialogFooter className="sm:justify-between">
        <div>{extraActions}</div>
        <div className="flex gap-2">
          <Button type="button" variant="outline" onClick={() => onDone()}>
            Cancel
          </Button>
          <Button type="submit">Save</Button>
        </div>
      </DialogFooter>
    </form>
  );
}
