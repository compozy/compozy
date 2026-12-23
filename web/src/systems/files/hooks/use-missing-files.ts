import { useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useSyncExternalStore } from "react";

import { filesErrorCode, type FilesRootRef } from "../adapters/files-api";
import { filesKeys } from "../lib/query-keys";
import { fileContentOptions, fileEntriesOptions } from "../lib/query-options";

/** The newest read decides: the file's own content, or the listing of its folder. */
function isMissing(client: QueryClient, root: FilesRootRef, path: string): boolean {
  const content = client.getQueryState(fileContentOptions(root, path, false).queryKey);
  const folder = path.split("/").slice(0, -1).join("/");
  // Only the listing with ignored files can tell that a file is gone.
  const listing = client.getQueryState(fileEntriesOptions(root, folder, true).queryKey);
  const gone = content?.status === "error" && filesErrorCode(content.error) === "file_not_found";
  const readAt = (gone ? content?.errorUpdatedAt : content?.dataUpdatedAt) ?? 0;
  if (!listing?.data || listing.data.truncated || listing.dataUpdatedAt <= readAt) return gone;
  return !listing.data.entries.some(entry => entry.path === path);
}

/** The open files that are gone from the disk, from the reads that the explorer already made. */
export function useMissingFiles(root: FilesRootRef, paths: readonly string[]): ReadonlySet<string> {
  const client = useQueryClient();
  const scope = filesKeys.root(root);
  const missing = useSyncExternalStore(
    notify =>
      client.getQueryCache().subscribe(event => {
        const settled =
          event.type === "removed" ||
          (event.type === "updated" &&
            (event.action.type === "success" || event.action.type === "error"));
        if (settled && scope.every((part, at) => event.query.queryKey[at] === part)) notify();
      }),
    // A string is a stable snapshot. A path can hold any character, so no separator is safe.
    () => JSON.stringify(paths.filter(path => isMissing(client, root, path)))
  );
  return new Set(JSON.parse(missing) as string[]);
}
