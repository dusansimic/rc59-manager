import type { ReactNode } from "react";

export function PagePlaceholder({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <div className="space-y-4">
      <h1 className="text-2xl font-semibold">{title}</h1>
      {children ?? <p className="text-sm text-muted-foreground">Not implemented yet.</p>}
    </div>
  );
}
