import { useQuery } from "@tanstack/react-query";
import { useState } from "react";

import type { FileContentResponse, FilesRootRef } from "../adapters/files-api";
import { fileViewerStale, fileViewerState } from "../lib/file-viewer-state";
import { fileContentOptions } from "../lib/query-options";

/**
 * Names the bytes a raw-route view shows, so the view loads again only for a changed file or a
 * reader's refresh. The size covers what the revision cannot tell: text past the read limit (a
 * large PDF can be plain text), and a daemon that sends one revision for every binary file.
 */
function bytesVersion(content: FileContentResponse, refreshes: number): string {
  return `${refreshes}:${content.revision ?? ""}:${content.size}`;
}

/**
 * The reads of one open file: its content, the sensitive gate that asks for a revealed read, and
 * the reader's own refreshes.
 */
export function useOpenFile(root: FilesRootRef, path: string) {
  const [revealed, setRevealed] = useState(false);
  const [refreshes, setRefreshes] = useState(0);
  const gated = useQuery(fileContentOptions(root, path, false));
  const reveal = useQuery({ ...fileContentOptions(root, path, true), enabled: revealed });
  const active = revealed ? reveal : gated;
  const state = fileViewerState(active);
  const content = "content" in state ? state.content : undefined;
  // The marks of the tabs follow the gated read, because the revealed one leaves the cache with
  // its view. So each revealed read asks for both, and the two agree on a file that is gone.
  const read = () => {
    if (revealed) void gated.refetch();
    return active.refetch();
  };
  return {
    state,
    content,
    stale: fileViewerStale(active),
    /** Counts the reader's refreshes, which load a view again even when nothing changed. */
    refreshes,
    version: content ? bytesVersion(content, refreshes) : "",
    refreshing: active.isFetching && !active.isPending,
    refresh: async () => {
      const result = await read();
      if (result.isSuccess) setRefreshes(count => count + 1);
    },
    retry: () => void read(),
    revealing: revealed && reveal.isPending,
    showContents: () => {
      setRevealed(true);
      void gated.refetch();
    },
  };
}

export type OpenFile = ReturnType<typeof useOpenFile>;
