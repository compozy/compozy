import { browserApi } from "../adapters/browser-api";
import type { BrowserHomeId, BrowserScope, BrowserTab } from "../types";

/** How long a close without an answer can keep the control of its page. */
export const CLOSE_HOLD_MS = 10_000;

/** The closes that did not end yet, by the key of their tab. */
const closing = new Map<string, Promise<unknown>>();

/**
 * Names the close that a page waits for. The end of a stream releases the control of its page, so
 * a waiting agent would get a page that is about to close.
 */
export function pageCloses(key: string, close: Promise<unknown>) {
  closing.set(key, close);
  const end = () => {
    if (closing.get(key) === close) closing.delete(key);
  };
  void close.then(end, end);
}

export function pageClose(key: string) {
  return closing.get(key);
}

/** Ends a connection after `close`, or after the limit. */
export function disconnectAfter(close: Promise<unknown>, socket: WebSocket) {
  const end = () => {
    clearTimeout(limit);
    socket.close();
  };
  const limit = setTimeout(end, CLOSE_HOLD_MS);
  void close.then(end, end);
}

/** Read all close candidates or confirm the catalog page that contains a recovered tab. */
export async function readWindowPages(
  scope: BrowserScope,
  home: BrowserHomeId,
  recoverId?: string
) {
  const pages = new Map<string, BrowserTab>();
  // Use one deadline across all pages. A hidden view must not block other window closes.
  const signal = AbortSignal.timeout(1_000);
  const cursors = new Set<string>();
  let cursor = "";
  do {
    if (cursors.has(cursor)) throw new Error("The Browser tab list repeated a cursor.");
    cursors.add(cursor);
    const filters = { cursor, limit: 100, session_id: home };
    const page = await browserApi.list(scope, filters, signal);
    signal.throwIfAborted();
    // Older daemons ignore the query parameter and would close a protected page.
    if (page.window_close !== true) return null;
    if (recoverId) {
      if (page.tabs?.some(tab => tab.tab_id === recoverId)) {
        // Reread the matching batch. A detail GET would wake a dormant guest before selection.
        const current = await browserApi.list(scope, filters, signal);
        signal.throwIfAborted();
        if (current.window_close !== true) return null;
        const match = current.tabs?.find(tab => tab.tab_id === recoverId);
        if (match) return [match];
        // A new lower ID can move the target past this batch. Only the fresh cursor still applies.
        cursor = current.next_cursor ?? "";
        continue;
      }
    } else {
      for (const tab of page.tabs ?? []) pages.set(tab.tab_id, tab);
    }
    cursor = page.next_cursor ?? "";
  } while (cursor);
  return [...pages.values()];
}
