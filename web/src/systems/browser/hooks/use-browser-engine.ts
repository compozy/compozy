import { useWindowQuery } from "@/hooks/use-window-query";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { browserQueries } from "../lib/query-options";
import { browserKeys } from "../lib/query-keys";
import { browserApi } from "../adapters/browser-api";
import type { BrowserProfileScope } from "../types";
export function useBrowserEngine(scope: BrowserProfileScope) {
  const client = useQueryClient();
  const query = useWindowQuery(browserQueries.engine(scope));
  const install = useMutation({
    mutationFn: () => browserApi.install(scope),
    onSuccess: data => {
      client.setQueryData(browserKeys.engine(scope), "status" in data ? data.status : data);
    },
  });
  return { ...query, install };
}
