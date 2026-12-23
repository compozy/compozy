import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/files";
import { toast } from "@compozy/ui";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";

import type { FilesRootRef } from "../adapters/files-api";
import { isPreviewRefusal } from "../lib/file-preview-grant";
import { canPreviewLive } from "../lib/html-preview";
import { filePreviewOptions } from "../lib/query-options";

export type HtmlPreview =
  /** No live page here: the file shows without its scripts. */
  | { kind: "static" }
  | { kind: "loading" }
  | { kind: "error"; retry: () => void }
  | {
      kind: "live";
      url: string;
      /** Moves when the page on screen is out of date. */
      version: string;
      /** Counts the hard reloads. */
      reloads: number;
      /** A newer version waits for its URL; the page on screen is the previous one. */
      updating: boolean;
      reload: () => void;
      /** Checks that the URL is still served; a lost one is replaced. */
      verify: () => void;
    };

/**
 * The live page of one HTML file. `version` is the version of its text and `refreshes` counts the
 * reader's refreshes: a move of either asks the daemon again. The daemon confirms the URL before
 * each load of the frame, because the `load` event does not tell an error page from the file.
 */
export function useHtmlPreview(
  root: FilesRootRef,
  path: string,
  version: string,
  refreshes: number
): HtmlPreview {
  const live = canPreviewLive(useCurrentComputerId(root.computerId));
  const [reloads, setReloads] = useState(0);
  const { data, error, isPlaceholderData, refetch } = useQuery({
    ...filePreviewOptions(root, path, version, refreshes),
    enabled: live,
  });
  if (!live) return { kind: "static" };
  if (!data) {
    if (!error) return { kind: "loading" };
    return isPreviewRefusal(error)
      ? { kind: "static" }
      : { kind: "error", retry: () => void refetch() };
  }
  const reload = async () => {
    const result = await refetch();
    if (result.isSuccess) setReloads(count => count + 1);
    else toast.error(m.files_couldnt_reload_the_preview({}, { locale: getLocale() }));
  };
  return {
    kind: "live",
    url: data.url,
    version: data.version,
    reloads,
    updating: isPlaceholderData,
    reload: () => void reload(),
    verify: () => void refetch({ cancelRefetch: false }),
  };
}
