import type { ReactNode } from "react";
import { Button } from "@/components/ui/button";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import type { Classroom } from "@/gen/rcm/v1/classrooms_pb";
import type { JobSpec } from "@/lib/startJob";

/** What every tab gets from the action panel. */
export interface OpCtx {
  classroom: Classroom;
  /** Selected hosts. */
  hostCount: number;
  /** Reason why a job can not start now (running job, missing account). */
  blocked?: string;
  /** Start a job. Returns the job id, or null when cancelled or failed (the error is shown). */
  start: (spec: JobSpec, hostIds?: bigint[]) => Promise<bigint | null>;
}

export function OptionSelect<T extends string>({
  id,
  value,
  onChange,
  options,
}: {
  id?: string;
  value: T;
  onChange: (v: T) => void;
  options: readonly { value: T; label: string }[];
}) {
  return (
    <Select value={value} onValueChange={(v) => onChange(v as T)}>
      <SelectTrigger id={id} className="w-full">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {options.map((o) => (
          <SelectItem key={o.value} value={o.value}>
            {o.label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

/** Submit button. The label shows the host count. Disabled for 0 hosts or when blocked. */
export function SubmitButton({
  ctx,
  label,
  hostCount = ctx.hostCount,
  variant,
  type = "submit",
  onClick,
  disabled,
  icon,
}: {
  ctx: OpCtx;
  label: string;
  hostCount?: number;
  variant?: "default" | "destructive" | "outline";
  type?: "submit" | "button";
  onClick?: () => void;
  disabled?: boolean;
  icon?: ReactNode;
}) {
  return (
    <Button
      type={type}
      variant={variant}
      onClick={onClick}
      disabled={hostCount === 0 || !!ctx.blocked || disabled}
      title={ctx.blocked}
    >
      {icon}
      {label} {hostCount === 1 ? "on 1 host" : `on ${hostCount} hosts`}
    </Button>
  );
}
