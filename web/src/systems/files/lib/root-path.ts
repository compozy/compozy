import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/files";
import type { QueryClient } from "@tanstack/react-query";

import { sessionDetailOptions } from "@/systems/session";
import { workspaceDetailOptions, worktreesListOptions } from "@/systems/workspace";

import type { FilesRootRef } from "../adapters/files-api";

/** Where a root is on the disk of its computer. */
export interface RootPaths {
  /** The checkout or worktree the root names. */
  base: string;
  /** The project's own checkout. */
  project: string;
}

/** Reads a root's folders for a desktop open, which must not guess them. */
export async function loadRootPaths(
  queryClient: QueryClient,
  root: FilesRootRef
): Promise<RootPaths> {
  const workspace = await queryClient.ensureQueryData(
    workspaceDetailOptions(root.workspaceId, root.computerId)
  );
  let worktreeId = root.kind === "workspace" ? root.worktreeId : undefined;
  if (root.kind === "session")
    worktreeId =
      (
        await queryClient.fetchQuery(
          sessionDetailOptions(root.workspaceId, root.sessionId, root.computerId)
        )
      ).worktree_id ?? undefined;
  const worktrees = worktreeId
    ? await queryClient.ensureQueryData(
        worktreesListOptions(root.workspaceId, true, undefined, root.computerId)
      )
    : undefined;
  const worktree = worktrees?.worktrees.find(item => item.id === worktreeId);
  if (worktreeId && !worktree)
    throw new Error(m.files_the_worktree_is_unavailable({}, { locale: getLocale() }));
  return {
    base: worktree?.path ?? workspace.workspace.root_dir,
    project: workspace.workspace.root_dir,
  };
}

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
