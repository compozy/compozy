import { useQuery } from "@tanstack/react-query";

import type { FilesRootRef } from "../adapters/files-api";
import { mediaPreviewKind } from "../lib/file-preview";
import { fileContentOptions } from "../lib/query-options";

/** What the menu offers for one file. Null means the read has not answered yet. */
export interface FileMenuFacts {
  /** The whole text; absent for a binary, truncated, sensitive or unreadable file. */
  contents: string | null | undefined;
  /** Absent for a sensitive file, which the raw-bytes route refuses, and for one that is gone. */
  downloadable: true | null | undefined;
}

const NOTHING: FileMenuFacts = { contents: undefined, downloadable: undefined };

/** Reads the file through the viewer's own content query, so an open file costs nothing. */
export function useFileMenuFacts(root: FilesRootRef, path: string, isFile: boolean): FileMenuFacts {
  // Media streams from the raw-bytes route and has no text to copy.
  const isMedia = isFile && mediaPreviewKind(path) !== null;
  const { data, isPending } = useQuery({
    ...fileContentOptions(root, path, false),
    enabled: isFile && !isMedia,
  });
  if (!isFile) return NOTHING;
  if (isMedia) return { contents: undefined, downloadable: true };
  if (isPending) return { contents: null, downloadable: null };
  if (!data || data.sensitive || data.kind === "sensitive") return NOTHING;
  return {
    contents: data.kind === "text" && !data.truncated ? data.text : undefined,
    downloadable: true,
  };
}
