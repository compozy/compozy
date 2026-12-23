import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/files";
import { toast } from "@compozy/ui";
import type { QueryClient } from "@tanstack/react-query";

import { sessionDetailOptions } from "@/systems/session";

import {
  createFilePreview,
  FilesApiError,
  type FilePreviewGrant,
  type FilesRootRef,
} from "../adapters/files-api";
import { openExternalLink } from "./file-preview";

/**
 * Asks the daemon for the page's URL. The same request renews a grant that is still alive and
 * returns its URL unchanged. A session has no preview route of its own, so its root is resolved
 * to the worktree it runs in, else the project checkout.
 */
export async function requestFilePreview(
  client: QueryClient,
  root: FilesRootRef,
  path: string,
  signal?: AbortSignal
): Promise<FilePreviewGrant> {
  if (root.kind === "workspace") return createFilePreview(root, path, {}, signal);
  const { workspaceId, sessionId } = root;
  const session = await client.fetchQuery(sessionDetailOptions(workspaceId, sessionId));
  return createFilePreview(
    { workspaceId, worktreeId: session.worktree_id ?? undefined },
    path,
    // A session owned by another profile still resolves, like every other session files read.
    { allProfiles: true },
    signal
  );
}

/** The daemon answered and will not serve this file as a page; asking again changes nothing. */
export function isPreviewRefusal(error: unknown): boolean {
  return (
    error instanceof FilesApiError &&
    error.code !== null &&
    error.status >= 400 &&
    error.status < 500 &&
    error.status !== 429
  );
}

/** Opens the page in the browser: a new tab here, the system browser from the desktop app. */
export async function openHtmlPreview(
  client: QueryClient,
  root: FilesRootRef,
  path: string
): Promise<void> {
  try {
    const { url } = await requestFilePreview(client, root, path);
    openExternalLink(new URL(url, window.location.origin).href);
  } catch {
    toast.error(m.files_couldnt_open_the_preview({}, { locale: getLocale() }));
  }
}
