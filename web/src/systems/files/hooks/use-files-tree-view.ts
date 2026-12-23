import type { FileTreeDecorations } from "@compozy/ui";
import { keepPreviousData, useQuery } from "@tanstack/react-query";

import { useDebouncedValue } from "@/hooks/use-debounced-input";

import type { FilesRootRef } from "../adapters/files-api";
import { fileFindOptions } from "../lib/query-options";
import { changedTreePaths, unlistedMatches } from "../lib/tree-expansion";
import type { FileTreeBridge } from "./use-file-tree-bridge";

/** The daemon answers at most this many names for one query. */
export const FIND_RESULT_LIMIT = 50;
const FILTER_DEBOUNCE_MS = 200;

export interface FilesTreeView {
  paths: readonly string[];
  decorations: FileTreeDecorations;
  /** The other folders' answer for the current filter; `idle` when the filter does not ask. */
  search: "idle" | "searching" | "done" | "failed";
  /** The other folders hold more matches than the daemon returns. */
  capped: boolean;
}

/**
 * What the tree shows over its listings: Changed only hides the rest, and a filter adds the names
 * that match in folders the tree has not listed. A match there has no Git status, so Changed only
 * filters the listed rows and asks for nothing.
 */
export function useFilesTreeView(
  root: FilesRootRef,
  bridge: Pick<FileTreeBridge, "paths" | "decorations">,
  options: { filter: string; changedOnly: boolean }
): FilesTreeView {
  const filter = options.filter.trim();
  const settled = useDebouncedValue(filter, FILTER_DEBOUNCE_MS);
  const asks = filter !== "" && !options.changedOnly;
  const find = useQuery({
    ...fileFindOptions(root, settled),
    enabled: asks && settled !== "",
    placeholderData: keepPreviousData,
  });
  if (options.changedOnly) {
    return {
      paths: changedTreePaths(bridge.paths, bridge.decorations),
      decorations: bridge.decorations,
      search: "idle",
      capped: false,
    };
  }
  if (!asks) {
    return { paths: bridge.paths, decorations: bridge.decorations, search: "idle", capped: false };
  }
  const results = find.data?.results ?? [];
  const matches = unlistedMatches(results, filter, bridge.paths);
  const decorations =
    matches.sensitive.length === 0
      ? bridge.decorations
      : {
          ...bridge.decorations,
          ...Object.fromEntries(matches.sensitive.map(path => [path, { sensitive: true }])),
        };
  const search =
    settled !== filter || find.isFetching ? "searching" : find.isError ? "failed" : "done";
  return {
    paths: [...bridge.paths, ...matches.paths],
    decorations,
    search,
    capped: search === "done" && results.length >= FIND_RESULT_LIMIT,
  };
}
