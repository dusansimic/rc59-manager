import { ShieldCheck } from "lucide-react";
import { type OpCtx, SubmitButton } from "@/components/ops/shared";

export function VerifyForm({ ctx }: { ctx: OpCtx }) {
  return (
    <div className="space-y-3">
      <p className="text-sm text-muted-foreground">
        Checks the login, sudo, the target user and scp on every selected host. Use it after you set
        up a classroom.
      </p>
      <SubmitButton
        ctx={ctx}
        type="button"
        label="Verify"
        icon={<ShieldCheck />}
        onClick={() => void ctx.start({ kind: "verify" })}
      />
    </div>
  );
}
