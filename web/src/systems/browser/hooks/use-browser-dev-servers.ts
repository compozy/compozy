import { useWindowQuery } from "@/hooks/use-window-query";
import { browserQueries } from "../lib/query-options";
import type { BrowserScope } from "../types";
export function useBrowserDevServers(scope: BrowserScope, enabled = true) {
  return useWindowQuery({
    ...browserQueries.servers(scope),
    enabled: enabled && Boolean(scope.workspaceId),
  });
}
