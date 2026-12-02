// Helpers for absolute POSIX paths of the teacher PC (local file browser).

export function joinPath(dir: string, name: string): string {
  return dir === "/" || dir === "" ? `/${name}` : `${dir.replace(/\/+$/, "")}/${name}`;
}

export interface Crumb {
  name: string;
  path: string;
}

/** Breadcrumbs of an absolute path. The first crumb is the root. */
export function breadcrumbs(path: string): Crumb[] {
  const crumbs: Crumb[] = [{ name: "/", path: "/" }];
  let acc = "";
  for (const part of path.split("/").filter(Boolean)) {
    acc += `/${part}`;
    crumbs.push({ name: part, path: acc });
  }
  return crumbs;
}

export function baseName(path: string): string {
  const p = path.replace(/\/+$/, "");
  return p.slice(p.lastIndexOf("/") + 1) || "/";
}
