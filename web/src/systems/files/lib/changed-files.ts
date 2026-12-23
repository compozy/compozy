import type { FileTreeStatus } from "@compozy/ui";

import type { FileEntry } from "../adapters/files-api";
import { entryDecoration } from "./file-tree-paths";

/** Folder listings that one look for changed files reads at most. */
const CHANGED_LISTING_LIMIT = 24;

export type ChangeStatus = Exclude<FileTreeStatus, "ignored">;

export interface ChangedFile {
  path: string;
  status: ChangeStatus;
}

const STATUS_LETTERS: Record<ChangeStatus, string> = {
  added: "A",
  modified: "M",
  deleted: "D",
  renamed: "R",
  untracked: "U",
  conflicted: "C",
  type_changed: "T",
};

export function changeLetter(status: ChangeStatus): string {
  return STATUS_LETTERS[status];
}

/**
 * Follows the folders that the daemon marks `contains_changes`, the shallow ones first, until it
 * has `limit` changed files. `folders` are the listings it needs: the ones it read and the next
 * ones to read.
 */
export function findChangedFiles(
  listings: ReadonlyMap<string, readonly FileEntry[]>,
  limit: number
): { folders: string[]; files: ChangedFile[] } {
  const folders: string[] = [];
  const files: ChangedFile[] = [];
  const queue = [""];
  while (files.length < limit && folders.length < CHANGED_LISTING_LIMIT) {
    const folder = queue.shift();
    if (folder === undefined) break;
    folders.push(folder);
    for (const entry of listings.get(folder) ?? []) {
      if (entry.kind === "directory") {
        if (entry.contains_changes) queue.push(entry.path);
        continue;
      }
      const status = entryDecoration(entry)?.status;
      if (status && status !== "ignored") files.push({ path: entry.path, status });
    }
  }
  return { folders, files: files.slice(0, limit) };
}
