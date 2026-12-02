// The backend writes "saved to <folder>/<hostname>" to the stdout of each collected host
// (and into the last event message). The job folder is the parent of these folders.

import type { HostRun } from "@/lib/jobState";

const PREFIX = "saved to ";

/** Local path from a "saved to <path>" line, or null. */
export function savedPath(text: string): string | null {
  for (const line of text.split("\n")) {
    if (line.startsWith(PREFIX)) return line.slice(PREFIX.length).trim() || null;
  }
  return null;
}

/** Local folder of a collect job (parent of the host folders), or null when no host saved files. */
export function collectJobFolder(
  hosts: Iterable<Pick<HostRun, "stdout" | "message">>,
): string | null {
  for (const h of hosts) {
    const p = savedPath(h.stdout) ?? savedPath(h.message);
    if (!p) continue;
    const i = p.replace(/\/+$/, "").lastIndexOf("/");
    if (i > 0) return p.slice(0, i);
  }
  return null;
}
