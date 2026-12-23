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

/**
 * Sends a reserved tab to `href`. A link of the tab's own document carries no referrer, so the page,
 * which is not trusted, does not learn the address of the app.
 */
function navigateTab(tab: Window, href: string): void {
  if (tab.closed) return;
  const link = tab.document.createElement("a");
  link.href = href;
  link.rel = "noreferrer";
  tab.document.body.append(link);
  link.click();
}

/**
 * Opens the page in the browser: a new tab here, the system browser from the desktop app. The URL
 * comes after a request, which can outlive the click that a browser needs to open a tab. The click
 * therefore reserves a blank tab. The desktop app denies it and gets the URL directly.
 */
export async function openHtmlPreview(
  client: QueryClient,
  root: FilesRootRef,
  path: string
): Promise<void> {
  const tab = window.open("", "_blank");
  if (tab) tab.opener = null;
  try {
    const { url } = await requestFilePreview(client, root, path);
    const href = new URL(url, window.location.origin).href;
    if (tab) navigateTab(tab, href);
    else openExternalLink(href);
  } catch {
    tab?.close();
    toast.error(m.files_couldnt_open_the_preview({}, { locale: getLocale() }));
  }
}
