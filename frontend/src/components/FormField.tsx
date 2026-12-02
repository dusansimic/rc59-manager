import type { ReactNode } from "react";
import { Label } from "@/components/ui/label";

/** Label + control + error text. Used with TanStack Form fields. */
export function FormField({
  label,
  htmlFor,
  errors,
  hint,
  children,
}: {
  label: string;
  htmlFor?: string;
  errors?: readonly unknown[];
  hint?: string;
  children: ReactNode;
}) {
  const msg = errors
    ?.map((e) =>
      typeof e === "string"
        ? e
        : e && typeof e === "object" && "message" in e
          ? String((e as { message: unknown }).message)
          : "",
    )
    .filter(Boolean)
    .join(", ");
  return (
    <div className="grid gap-1.5">
      <Label htmlFor={htmlFor}>{label}</Label>
      {children}
      {hint && !msg && <p className="text-xs text-muted-foreground">{hint}</p>}
      {msg && <p className="text-xs text-destructive">{msg}</p>}
    </div>
  );
}
