import { useMutation, useQuery } from "@connectrpc/connect-query";
import { useForm } from "@tanstack/react-form";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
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
import { AccountRole, AccountService } from "@/gen/rcm/v1/accounts_pb";
import { SettingsService } from "@/gen/rcm/v1/settings_pb";
import { SessionService } from "@/gen/rcm/v1/session_pb";
import { useInvalidateAll } from "@/hooks/useInvalidate";
import { toastError } from "@/lib/errors";
import { useUnlockStore } from "@/stores/unlock";
import { FormField } from "./FormField";

/** Mounted once in the app shell. Opened through useUnlockStore.getState().request(accountId). */
export function UnlockDialog() {
  const accountId = useUnlockStore((s) => s.accountId);
  const finish = useUnlockStore((s) => s.finish);
  const open = accountId !== null;
  return (
    <Dialog open={open} onOpenChange={(o) => !o && finish(false)}>
      <DialogContent>{open && <UnlockForm accountId={accountId} onDone={finish} />}</DialogContent>
    </Dialog>
  );
}

function UnlockForm({ accountId, onDone }: { accountId: bigint; onDone: (ok: boolean) => void }) {
  const accounts = useQuery(AccountService.method.listAccounts, {});
  const settings = useQuery(SettingsService.method.getSettings, {});
  const invalidate = useInvalidateAll();
  const unlock = useMutation(SessionService.method.unlock, {
    onSuccess: () => {
      invalidate();
      onDone(true);
    },
    onError: (e) => toastError(e, "Unlock failed"),
  });
  const manage = (accounts.data?.accounts ?? []).filter((a) => a.role === AccountRole.MANAGE);
  const minutes = settings.data?.settings?.idleLockMin ?? 60;

  const form = useForm({
    defaultValues: { account: accountId.toString(), password: "" },
    onSubmit: ({ value }) =>
      unlock
        .mutateAsync({ accountId: BigInt(value.account), password: value.password })
        .catch(() => {}),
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
        <DialogTitle>Unlock account</DialogTitle>
        <DialogDescription>
          The password stays in memory only. It is removed after {minutes} minutes without use or
          when you click Lock.
        </DialogDescription>
      </DialogHeader>
      <form.Field name="account">
        {(f) => (
          <FormField label="Account" htmlFor="unlock-account">
            <Select value={f.state.value} onValueChange={f.handleChange}>
              <SelectTrigger id="unlock-account" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {manage.map((a) => (
                  <SelectItem key={a.id.toString()} value={a.id.toString()}>
                    {a.label} ({a.username})
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </FormField>
        )}
      </form.Field>
      <form.Field
        name="password"
        validators={{ onSubmit: ({ value }) => (value ? undefined : "Password is required") }}
      >
        {(f) => (
          <FormField label="Password" htmlFor="unlock-password" errors={f.state.meta.errors}>
            <Input
              id="unlock-password"
              type="password"
              autoComplete="off"
              autoFocus
              value={f.state.value}
              onChange={(e) => f.handleChange(e.target.value)}
            />
          </FormField>
        )}
      </form.Field>
      <DialogFooter>
        <Button type="button" variant="outline" onClick={() => onDone(false)}>
          Cancel
        </Button>
        <Button type="submit" disabled={unlock.isPending}>
          Unlock
        </Button>
      </DialogFooter>
    </form>
  );
}
