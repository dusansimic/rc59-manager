import { useMutation, useQuery } from "@connectrpc/connect-query";
import { useForm } from "@tanstack/react-form";
import { Pencil, Plus, Trash2 } from "lucide-react";
import { useState } from "react";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { FormField } from "@/components/FormField";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { type Account, AccountRole, AccountService } from "@/gen/rcm/v1/accounts_pb";
import { useInvalidateAll } from "@/hooks/useInvalidate";
import { toastError } from "@/lib/errors";

const required = ({ value }: { value: string }) => (value.trim() ? undefined : "Required");

export function Accounts() {
  const { data, error, isPending } = useQuery(AccountService.method.listAccounts, {});
  const invalidate = useInvalidateAll();
  const [editing, setEditing] = useState<Account | "new" | null>(null);
  const [deleting, setDeleting] = useState<Account | null>(null);
  const del = useMutation(AccountService.method.deleteAccount, {
    onSuccess: invalidate,
    onError: (e) => toastError(e, "Delete failed"),
  });

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between">
        <h1 className="text-xl font-semibold">Accounts</h1>
        <Button size="sm" onClick={() => setEditing("new")}>
          <Plus /> New account
        </Button>
      </div>
      {isPending && <p className="text-sm text-muted-foreground">Loading...</p>}
      {error && <p className="text-sm text-destructive">{error.message}</p>}
      {data && (
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Label</TableHead>
              <TableHead>Username</TableHead>
              <TableHead>Role</TableHead>
              <TableHead className="w-24" />
            </TableRow>
          </TableHeader>
          <TableBody>
            {data.accounts.map((a) => (
              <TableRow key={a.id.toString()}>
                <TableCell>{a.label}</TableCell>
                <TableCell className="font-mono">{a.username}</TableCell>
                <TableCell>
                  <Badge variant={a.role === AccountRole.MANAGE ? "default" : "secondary"}>
                    {a.role === AccountRole.MANAGE ? "manage" : "target"}
                  </Badge>
                </TableCell>
                <TableCell className="text-right">
                  <Button
                    size="icon-sm"
                    variant="ghost"
                    aria-label="Edit"
                    onClick={() => setEditing(a)}
                  >
                    <Pencil />
                  </Button>
                  <Button
                    size="icon-sm"
                    variant="ghost"
                    aria-label="Delete"
                    onClick={() => setDeleting(a)}
                  >
                    <Trash2 />
                  </Button>
                </TableCell>
              </TableRow>
            ))}
            {data.accounts.length === 0 && (
              <TableRow>
                <TableCell colSpan={4} className="text-center text-muted-foreground">
                  No accounts yet. Add a manage account (teacher) and a target account (student).
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      )}
      <Dialog open={editing !== null} onOpenChange={(o) => !o && setEditing(null)}>
        <DialogContent>
          {editing !== null && (
            <AccountForm
              account={editing === "new" ? undefined : editing}
              onDone={() => setEditing(null)}
            />
          )}
        </DialogContent>
      </Dialog>
      <ConfirmDialog
        open={deleting !== null}
        onOpenChange={(o) => !o && setDeleting(null)}
        title={`Delete account "${deleting?.label ?? ""}"?`}
        description="Classrooms that use this account must be changed first."
        onConfirm={() => deleting && del.mutate({ id: deleting.id })}
      />
    </div>
  );
}

function AccountForm({ account, onDone }: { account?: Account; onDone: () => void }) {
  const invalidate = useInvalidateAll();
  const create = useMutation(AccountService.method.createAccount);
  const update = useMutation(AccountService.method.updateAccount);
  const form = useForm({
    defaultValues: {
      label: account?.label ?? "",
      username: account?.username ?? "",
      role: String(account?.role ?? AccountRole.MANAGE),
    },
    onSubmit: async ({ value }) => {
      const body = {
        label: value.label.trim(),
        username: value.username.trim(),
        role: Number(value.role) as AccountRole,
      };
      try {
        if (account) await update.mutateAsync({ id: account.id, ...body });
        else await create.mutateAsync(body);
        await invalidate();
        onDone();
      } catch (e) {
        toastError(e, "Save failed");
      }
    },
  });
  return (
    <form
      className="grid gap-4"
      onSubmit={(e) => {
        e.preventDefault();
        void form.handleSubmit();
      }}
    >
      <DialogHeader>
        <DialogTitle>{account ? "Edit account" : "New account"}</DialogTitle>
      </DialogHeader>
      <form.Field name="label" validators={{ onSubmit: required }}>
        {(f) => (
          <FormField label="Label" htmlFor="acc-label" errors={f.state.meta.errors}>
            <Input
              id="acc-label"
              autoFocus
              value={f.state.value}
              onChange={(e) => f.handleChange(e.target.value)}
            />
          </FormField>
        )}
      </form.Field>
      <form.Field name="username" validators={{ onSubmit: required }}>
        {(f) => (
          <FormField
            label="Username"
            htmlFor="acc-user"
            errors={f.state.meta.errors}
            hint="Linux user on the remote hosts."
          >
            <Input
              id="acc-user"
              value={f.state.value}
              onChange={(e) => f.handleChange(e.target.value)}
            />
          </FormField>
        )}
      </form.Field>
      <form.Field name="role">
        {(f) => (
          <FormField
            label="Role"
            htmlFor="acc-role"
            hint="Manage: logs in over SSH and runs sudo. Target: owns the pushed files."
          >
            <Select value={f.state.value} onValueChange={f.handleChange}>
              <SelectTrigger id="acc-role" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={String(AccountRole.MANAGE)}>manage</SelectItem>
                <SelectItem value={String(AccountRole.TARGET)}>target</SelectItem>
              </SelectContent>
            </Select>
          </FormField>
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
