/** `web/**, *.go` → `["web/**", "*.go"]` (US-014.AC-3). */
export function splitGlobs(value: string): string[] {
  return value
    .split(",")
    .map(glob => glob.trim())
    .filter(glob => glob !== "");
}

/**
 * The include glob for everything under `folder`, or null when the field cannot say it: the
 * daemon has no escape for a glob character, and a comma splits the field.
 */
export function folderGlob(folder: string): string | null {
  const path = folder.replace(/\/+$/, "");
  if (path === "" || path !== path.trim() || /[*?[\]{},\\]|^[:!/]/.test(path)) return null;
  return `${path}/**`;
}
