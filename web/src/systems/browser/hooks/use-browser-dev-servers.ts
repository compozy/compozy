import { useQuery } from "@tanstack/react-query";
import { browserQueries } from "../lib/query-options";
import type { BrowserScope } from "../types";
export function useBrowserDevServers(scope: BrowserScope, enabled = true) {
  return useQuery({
    ...browserQueries.servers(scope),
    enabled: enabled && Boolean(scope.workspaceId),
  });
}
