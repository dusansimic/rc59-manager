import { Copy } from "lucide-react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { collectJobFolder } from "@/lib/collect";
import type { JobView } from "@/lib/jobState";

/** Local folder of a finished collect job. The path comes from the backend output. */
export function CollectPath({ view }: { view: JobView }) {
  const path = collectJobFolder(view.hosts.values());
  if (!path) return null;
  return (
    <div className="flex items-center gap-2 text-sm">
      <span className="text-muted-foreground">Collected to</span>
      <code
        data-testid="collect-path"
        className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs break-all"
      >
        {path}
      </code>
      <Button
        size="xs"
        variant="outline"
        onClick={() =>
          navigator.clipboard.writeText(path).then(
            () => toast.success("Path copied"),
            () => toast.error("Could not copy"),
          )
        }
      >
        <Copy /> Copy path
      </Button>
    </div>
  );
}
