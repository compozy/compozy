import { useQueries } from "@tanstack/react-query";
import { useState } from "react";

import type { FileEntry, FilesRootRef } from "../adapters/files-api";
import { findChangedFiles, type ChangedFile } from "../lib/changed-files";
import { fileEntriesOptions } from "../lib/query-options";

/**
 * A few changed files of a root, from the same cached listings as the tree. The daemon has no list
 * of all changes for a root, so this reads the folders that contain changes, up to a limit.
 */
export function useChangedFiles(
  root: FilesRootRef,
  options: { showIgnored: boolean; limit: number }
): { files: ChangedFile[]; pending: boolean } {
  const [folders, setFolders] = useState<readonly string[]>([""]);
  const results = useQueries({
    queries: folders.map(path => fileEntriesOptions(root, path, options.showIgnored)),
  });
  const listings = new Map<string, readonly FileEntry[]>();
  folders.forEach((path, index) => {
    const data = results[index]?.data;
    if (data) listings.set(path, data.entries);
  });
  const found = findChangedFiles(listings, options.limit);
  // Each listing can name folders to read next, so the set grows until no new folder shows up.
  if (found.folders.join("\n") !== folders.join("\n")) setFolders(found.folders);
  return { files: found.files, pending: results.some(result => result.isPending) };
}
