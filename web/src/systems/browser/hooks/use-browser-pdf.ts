import { useQuery } from "@tanstack/react-query";
import { browserQueries } from "../lib/query-options";
import type { BrowserScope } from "../types";

export function useBrowserPdf(scope: BrowserScope, tabId: string, docId: string) {
  return useQuery(browserQueries.pdf(scope, tabId, docId));
}
