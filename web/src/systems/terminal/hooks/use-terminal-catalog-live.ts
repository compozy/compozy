import { useSelector } from "@xstate/store-react";

import type { TerminalQueryScope } from "../lib/catalog-query";
import { terminalInputRequestsQuery } from "../lib/query-options";
import { terminalCatalogLiveScope, terminalCatalogLiveStore } from "../lib/terminal-catalog-live";

/** Whether an open stream keeps the terminal requests of this scope current. */
export function useTerminalCatalogLive(scope: TerminalQueryScope): boolean {
  const key = terminalCatalogLiveScope(terminalInputRequestsQuery(scope).queryKey);
  return useSelector(terminalCatalogLiveStore, ({ context }) => (context.sources[key] ?? 0) > 0);
}
