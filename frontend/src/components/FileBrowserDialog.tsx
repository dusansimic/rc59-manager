import { useQuery } from "@connectrpc/connect-query";
import { ChevronRight, File, Folder, Home } from "lucide-react";
import { Fragment, useState } from "react";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { LocalFsService } from "@/gen/rcm/v1/fs_pb";
import { errorMessage } from "@/lib/errors";
import { baseName, breadcrumbs, joinPath } from "@/lib/paths";
import { cn } from "@/lib/utils";
import { formatBytes } from "@/components/HostOutput";

const LAST_DIR_KEY = "rcm-last-source-dir";

function loadLastDir(): string {
  try {
    return localStorage.getItem(LAST_DIR_KEY) ?? "";
  } catch {
    return "";
  }
}

function saveLastDir(p: string) {
  try {
    localStorage.setItem(LAST_DIR_KEY, p);
  } catch {
    // Storage can be blocked. The last folder is only a convenience.
  }
}

/** Browse the disk of the teacher PC and pick files and folders (absolute paths). */
export function FileBrowserDialog({
  open,
  onOpenChange,
  initial,
  onPick,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** Paths that are already chosen. */
  initial: readonly string[];
  onPick: (paths: string[]) => void;
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-2xl">
        {open && (
          <Browser
            initial={initial}
            onCancel={() => onOpenChange(false)}
            onPick={(p) => {
              onPick(p);
              onOpenChange(false);
            }}
          />
        )}
      </DialogContent>
    </Dialog>
  );
}

function Browser({
  initial,
  onCancel,
  onPick,
}: {
  initial: readonly string[];
  onCancel: () => void;
  onPick: (paths: string[]) => void;
}) {
  const [dir, setDir] = useState(loadLastDir); // "" = home
  const [hidden, setHidden] = useState(false);
  const [picked, setPicked] = useState<ReadonlySet<string>>(new Set(initial));
  const list = useQuery(LocalFsService.method.listDir, { path: dir, showHidden: hidden });
  const home = useQuery(LocalFsService.method.getHome, {});
  const cur = list.data?.path ?? dir;

  const go = (p: string) => {
    setDir(p);
    saveLastDir(p);
  };
  const toggle = (p: string) =>
    setPicked((s) => {
      const n = new Set(s);
      if (n.has(p)) n.delete(p);
      else n.add(p);
      return n;
    });

  return (
    <>
      <DialogHeader>
        <DialogTitle>Choose files and folders</DialogTitle>
        <DialogDescription>
          Files on this computer. Tick the items to send. Click a folder name to open it.
        </DialogDescription>
      </DialogHeader>
      <div className="flex items-center gap-1">
        <Button
          type="button"
          size="xs"
          variant="outline"
          disabled={!home.data}
          onClick={() => home.data && go(home.data.home)}
        >
          <Home /> Home
        </Button>
        <nav className="flex min-w-0 flex-1 flex-wrap items-center text-sm" aria-label="Path">
          {list.data &&
            breadcrumbs(cur).map((c, i) => (
              <Fragment key={c.path}>
                {i > 1 && <ChevronRight className="size-3 text-muted-foreground" />}
                <button
                  type="button"
                  className="rounded px-1 hover:bg-accent"
                  onClick={() => go(c.path)}
                >
                  {c.name}
                </button>
              </Fragment>
            ))}
        </nav>
        <label className="flex items-center gap-1.5 text-xs text-muted-foreground">
          <Checkbox checked={hidden} onCheckedChange={(v) => setHidden(v === true)} />
          Hidden
        </label>
      </div>
      <div className="h-80 overflow-auto rounded-md border">
        {list.error && <p className="p-3 text-sm text-destructive">{errorMessage(list.error)}</p>}
        {list.isPending && <p className="p-3 text-sm text-muted-foreground">Loading...</p>}
        {list.data && (
          <ul>
            {list.data.parent && (
              <li>
                <button
                  type="button"
                  className="flex w-full items-center gap-2 px-3 py-1.5 text-left text-sm hover:bg-accent"
                  onClick={() => go(list.data.parent)}
                >
                  <Folder className="size-4 text-muted-foreground" /> ..
                </button>
              </li>
            )}
            {list.data.entries.map((e) => {
              const full = joinPath(cur, e.name);
              return (
                <li
                  key={e.name}
                  className={cn(
                    "flex items-center gap-2 px-3 py-1",
                    picked.has(full) && "bg-primary/10",
                  )}
                >
                  <Checkbox
                    checked={picked.has(full)}
                    onCheckedChange={() => toggle(full)}
                    aria-label={`Select ${e.name}`}
                  />
                  {e.isDir ? (
                    <Folder className="size-4 shrink-0 text-sky-400" />
                  ) : (
                    <File className="size-4 shrink-0 text-muted-foreground" />
                  )}
                  <button
                    type="button"
                    className="min-w-0 flex-1 truncate text-left text-sm hover:underline"
                    onClick={() => (e.isDir ? go(full) : toggle(full))}
                  >
                    {e.name}
                  </button>
                  {!e.isDir && (
                    <span className="shrink-0 text-xs text-muted-foreground">
                      {formatBytes(e.size)}
                    </span>
                  )}
                </li>
              );
            })}
            {list.data.entries.length === 0 && (
              <li className="p-3 text-sm text-muted-foreground">Empty folder.</li>
            )}
          </ul>
        )}
      </div>
      <div className="max-h-20 overflow-auto text-xs text-muted-foreground">
        {picked.size === 0 ? "Nothing chosen." : [...picked].map((p) => baseName(p)).join(", ")}
      </div>
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onCancel}>
          Cancel
        </Button>
        <Button type="button" disabled={picked.size === 0} onClick={() => onPick([...picked])}>
          Use {picked.size} item{picked.size === 1 ? "" : "s"}
        </Button>
      </DialogFooter>
    </>
  );
}
