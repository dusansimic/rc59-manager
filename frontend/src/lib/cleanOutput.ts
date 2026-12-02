// The backend dry run writes this to the stdout of a host:
//   dry run: <mode> of <resolved path>
//   <entry>            (at most 50 lines)
//   items in the folder: <count> (first <n> shown)

export interface CleanListing {
  /** First line, for example "dry run: contents of /home/student/Desktop/x". */
  header: string;
  entries: string[];
  /** Number of items in the folder, as counted on the host. Falls back to the listed entries. */
  count: number;
}

export function parseCleanOutput(stdout: string): CleanListing {
  let header = "";
  let count: number | null = null;
  const entries: string[] = [];
  for (const line of stdout.split("\n")) {
    if (!line.trim()) continue;
    const m = /^items in the folder: (\d+)/.exec(line);
    if (m) count = Number(m[1]);
    else if (line.startsWith("dry run: ")) header = line;
    else if (!line.startsWith("RCM_")) entries.push(line);
  }
  return { header, entries, count: count ?? entries.length };
}
