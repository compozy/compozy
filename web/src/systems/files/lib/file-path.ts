/** Whether `path` already names a place on disk, such as a link that leaves the root. */
export function isAbsoluteFilePath(path: string): boolean {
  return /^(\/|\\\\|[A-Za-z]:[\\/]|~\/)/.test(path);
}

/** `path` under `base`, written with the separator that the root's computer uses. */
export function absolutePath(base: string, path: string): string {
  if (isAbsoluteFilePath(path)) return path;
  const windows = /^([A-Za-z]:([\\/]|$)|\\\\)/.test(base);
  const folder = base.replace(/[\\/]+$/, "");
  const relative = path.replace(/\/+$/, "");
  // A disk root (`/`, `C:\`) is nothing without its separator.
  if (relative === "") return folder === "" || /^[A-Za-z]:$/.test(folder) ? base : folder;
  return windows ? `${folder}\\${relative.replaceAll("/", "\\")}` : `${folder}/${relative}`;
}

/** The last segment of a path, without a trailing separator. */
export function pathName(path: string): string {
  return (
    path
      .replace(/[\\/]+$/, "")
      .split(/[\\/]/)
      .at(-1) ?? ""
  );
}

/**
 * `path` relative to `base`, with `/` between its segments; null when it is not below `base`. Both
 * are absolute paths of one computer.
 */
export function pathBelow(base: string, path: string): string | null {
  const windows = /^([A-Za-z]:([\\/]|$)|\\\\)/.test(base);
  const plain = (value: string) => (windows ? value.replaceAll("\\", "/") : value);
  const folder = `${plain(base).replace(/\/+$/, "")}/`;
  const target = plain(path);
  return target.startsWith(folder) && target.length > folder.length
    ? target.slice(folder.length)
    : null;
}
