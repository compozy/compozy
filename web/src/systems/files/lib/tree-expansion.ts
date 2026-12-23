import type { FileTreeDecorations } from "@compozy/ui";

import type { FileFindMatch } from "../adapters/files-api";
import { ancestorListings } from "./file-tree-paths";

/** The ancestor directories of a tree path (`dir/`), shallowest first. */
function treeAncestors(path: string): string[] {
  return ancestorListings(path.replace(/\/$/, "")).map(directory => `${directory}/`);
}

/**
 * The expanded folders after the tree reported `open`. The tree knows only the rows it shows, so
 * a folder that is not listed yet, or that a view hides, stays expanded. A folder is gone from the
 * disk only when `complete` holds its parent (`dir/`, or empty for the root): a listing that shows
 * every entry, with no ignored one left out and no cap reached.
 */
export function mergeExpansion(
  previous: readonly string[],
  open: readonly string[],
  rows: { shown: readonly string[]; listed: readonly string[]; complete: readonly string[] }
): string[] {
  const shown = new Set(rows.shown);
  const listed = new Set(rows.listed);
  const complete = new Set(rows.complete);
  const isGone = (directory: string) =>
    !listed.has(directory) && complete.has(treeAncestors(directory).at(-1) ?? "");
  const kept = previous.filter(
    directory =>
      !shown.has(directory) && !isGone(directory) && !treeAncestors(directory).some(isGone)
  );
  return [...new Set([...open, ...kept])];
}

/**
 * The rows of Changed only: each changed file, what a new folder holds, each folder that holds a
 * change it has not listed yet, and the folders above them.
 */
export function changedTreePaths(
  paths: readonly string[],
  decorations: FileTreeDecorations
): string[] {
  const keep = new Set<string>();
  for (const path of paths) {
    const ancestors = treeAncestors(path);
    const decoration = decorations[path];
    const status = decoration?.status;
    const changed =
      decoration?.containsChanges === true ||
      (status !== undefined && status !== "ignored") ||
      ancestors.some(directory => decorations[directory]?.status === "untracked");
    if (!changed) continue;
    keep.add(path);
    for (const directory of ancestors) keep.add(directory);
  }
  return paths.filter(path => keep.has(path));
}

/**
 * Name matches that the tree has not listed, with the folders above them. The daemon matches
 * loosely and the tree filters by substring, so only the matches the tree can show are kept.
 */
export function unlistedMatches(
  matches: readonly FileFindMatch[],
  filter: string,
  listed: readonly string[]
): { paths: string[]; sensitive: string[] } {
  const needle = filter.trim().replaceAll("\\", "/").toLowerCase();
  const known = new Set(listed);
  const added = new Set<string>();
  const sensitive: string[] = [];
  for (const match of matches) {
    const path = match.kind === "directory" ? `${match.path}/` : match.path;
    if (known.has(path) || !path.toLowerCase().includes(needle)) continue;
    for (const directory of treeAncestors(path)) if (!known.has(directory)) added.add(directory);
    added.add(path);
    if (match.sensitive) sensitive.push(path);
  }
  return { paths: [...added], sensitive };
}
