import type { QueryClient } from "@tanstack/react-query";
import { browserApi } from "../adapters/browser-api";
import type { BrowserScope, BrowserTab } from "../types";
import { browserKeys } from "./query-keys";
import { browserQueries } from "./query-options";

/** Whether a read of the page is in progress. The read of a sleeping page wakes it. */
export function isBrowserTabRead(client: QueryClient, scope: BrowserScope, id: string) {
  return client.getQueryState(browserKeys.tab(scope, id))?.fetchStatus === "fetching";
}

/**
 * The read that wakes a page of the desktop app ends only after a window hosts the page. After the
 * app asks for the page, this second read gets the view that a window mounts.
 */
export async function readAttachingView(
  client: QueryClient,
  scope: BrowserScope,
  id: string,
  signal?: AbortSignal
) {
  const view = await browserApi.get(scope, id, signal);
  // The first read can end before this one. Its answer is the final one.
  if (view.state === "attaching" && isBrowserTabRead(client, scope, id))
    client.setQueryData(browserKeys.tab(scope, id), view);
  return view;
}

/**
 * The first view of a page, for a caller that opens its window. A sleeping page of the desktop app
 * gives its attaching view, because its read waits for that window.
 */
export function firstBrowserTab(client: QueryClient, scope: BrowserScope, id: string) {
  const options = browserQueries.tab(scope, id);
  return new Promise<BrowserTab | undefined>(resolve => {
    const stop = client.getQueryCache().subscribe(() => {
      const view = client.getQueryData(options.queryKey);
      if (view) finish(view);
    });
    function finish(view?: BrowserTab) {
      stop();
      resolve(view);
    }
    client.fetchQuery(options).then(finish, () => finish());
  });
}
