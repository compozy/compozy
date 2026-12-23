import { useQueryClient } from "@tanstack/react-query";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";

import type { FilesRootRef } from "../adapters/files-api";
import { textPreviewKind } from "../lib/file-preview";
import { openHtmlPreview } from "../lib/file-preview-grant";
import { canPreviewLive } from "../lib/html-preview";

/**
 * Opens an HTML file of the root as a page in the browser; `undefined` where there is no page to
 * open. `path` is root-relative, null for a folder or a file outside the root.
 */
export function useOpenHtmlPreview(
  root: FilesRootRef,
  path: string | null
): (() => void) | undefined {
  const client = useQueryClient();
  const computerId = useCurrentComputerId(root.computerId);
  if (path === null || textPreviewKind(path) !== "html" || !canPreviewLive(computerId)) {
    return undefined;
  }
  return () => void openHtmlPreview(client, root, path);
}
