import { desktopShellBridge, type OpenTarget } from "@/systems/os";
import { keepPreviousData, queryOptions } from "@tanstack/react-query";

import {
  findFiles,
  listFileEntries,
  readFileContent,
  searchFileContents,
  type FileSearchParams,
  type FilesRootRef,
} from "../adapters/files-api";
import { requestFilePreview } from "./file-preview-grant";
import { consumeFreshListing } from "./fresh-listings";
import { withListingSlot } from "./listing-slots";
import { filesKeys } from "./query-keys";

/**
 * `useFilesAutoRefresh` owns the refresh of a root's queries, and only for a window on screen.
 * Query's own trigger would also read for the hidden windows that the shell keeps mounted.
 */
const OWNED_REFRESH = { refetchOnWindowFocus: false } as const;

/** A fresh listing is reused on re-expand (US-001.AC-3); Refresh invalidates explicitly. */
export const ENTRIES_STALE_MS = 30_000;

/**
 * How long a listing or file nobody shows stays cached. Collapsed folders and closed files have
 * no observer, so a long session's cache is bounded by what was used in this window (P-5).
 */
export const FILES_CACHE_GC_MS = 5 * 60_000;

export function fileEntriesOptions(root: FilesRootRef, path: string, showIgnored: boolean) {
  return queryOptions({
    queryKey: filesKeys.entries(root, path, showIgnored),
    queryFn: ({ signal, queryKey }) =>
      withListingSlot(
        () =>
          listFileEntries(
            root,
            path,
            { showIgnored, fresh: consumeFreshListing(queryKey) },
            signal
          ),
        signal
      ),
    ...OWNED_REFRESH,
    staleTime: ENTRIES_STALE_MS,
    gcTime: FILES_CACHE_GC_MS,
    retry: false,
  });
}

/**
 * One file's content. A revealed read is never kept once its view closes, so the sensitive
 * gate returns when the file is reopened (US-004.AC-4).
 */
export function fileContentOptions(root: FilesRootRef, path: string, reveal: boolean) {
  return queryOptions({
    queryKey: filesKeys.content(root, path, reveal),
    queryFn: ({ signal }) => readFileContent(root, path, { reveal }, signal),
    ...OWNED_REFRESH,
    staleTime: reveal ? 0 : ENTRIES_STALE_MS,
    gcTime: reveal ? 0 : FILES_CACHE_GC_MS,
    retry: false,
  });
}

const PREVIEW_RENEW_MIN_MS = 30_000;
const PREVIEW_RENEW_MAX_MS = 5 * 60_000;

/**
 * The page URL of one HTML file, renewed well before it expires while a preview shows it. A
 * renewal answers with the same URL, so the page keeps its state. A new `version` of the text or a
 * refresh asks again, and the answer before it stays in use meanwhile.
 *
 * The answer's own `version` decides when the page loads again. It holds the daemon's revision,
 * which covers the file itself and all that the page asked for, and not the version of the text:
 * the two learn of one change in separate responses, and each would load the page. A URL is a
 * credential: it leaves the cache with the last preview that uses it.
 */
export function filePreviewOptions(
  root: FilesRootRef,
  path: string,
  version: string,
  refreshes: number
) {
  return queryOptions({
    queryKey: filesKeys.preview(root, path, version, refreshes),
    queryFn: async ({ client, signal }) => {
      const grant = await requestFilePreview(client, root, path, signal);
      const halfLife = (Date.parse(grant.expires_at) - Date.now()) / 2;
      const renewMs = Math.min(PREVIEW_RENEW_MAX_MS, Math.max(PREVIEW_RENEW_MIN_MS, halfLife));
      return { url: grant.url, version: `${refreshes}:${grant.revision}`, renewMs };
    },
    placeholderData: keepPreviousData,
    refetchInterval: ({ state }) => {
      if (!state.data) return false;
      return state.status === "error" ? PREVIEW_RENEW_MIN_MS : state.data.renewMs;
    },
    refetchIntervalInBackground: true,
    refetchOnMount: "always",
    ...OWNED_REFRESH,
    staleTime: PREVIEW_RENEW_MAX_MS,
    gcTime: 0,
    retry: false,
  });
}

/** The apps of this computer, not files of a root: Query's own trigger keeps them current. */
export function openTargetsOptions() {
  return queryOptions({
    queryKey: filesKeys.openTargets(),
    queryFn: async () => (await desktopShellBridge()?.files?.listOpenTargets?.()) ?? [],
    staleTime: 30_000,
  });
}

/**
 * The split button's primary target: the last-used one while it is still offered, else the
 * first editor, else the file manager (US-006.AC-1, AC-5).
 */
export function primaryOpenTarget(
  targets: readonly OpenTarget[],
  remembered: string
): OpenTarget | undefined {
  return (
    targets.find(target => target.id === remembered) ??
    targets.find(target => target.kind === "editor") ??
    targets.find(target => target.kind === "reveal")
  );
}

/** The explorer's index refreshes on the daemon every 15 s; a repeat query reuses its answer. */
const FIND_STALE_MS = 15_000;

/**
 * Go to file results for one query. Each query has its own key, so a slow answer to an older
 * query never replaces the newest one (US-013.EC-4); an abandoned request is aborted.
 */
export function fileFindOptions(root: FilesRootRef, q: string) {
  return queryOptions({
    queryKey: filesKeys.find(root, q),
    queryFn: ({ signal }) => findFiles(root, q, signal),
    ...OWNED_REFRESH,
    staleTime: FIND_STALE_MS,
    retry: false,
  });
}

/** One content search; never stale-cached, since files change under an agent. */
export function fileSearchOptions(root: FilesRootRef, params: FileSearchParams) {
  return queryOptions({
    queryKey: filesKeys.search(root, params),
    queryFn: ({ signal }) => searchFileContents(root, params, signal),
    ...OWNED_REFRESH,
    staleTime: 0,
    gcTime: 60_000,
    retry: false,
  });
}
