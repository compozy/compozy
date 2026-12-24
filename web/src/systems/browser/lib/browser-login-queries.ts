import { queryOptions } from "@tanstack/react-query";
import { BrowserApiError } from "../adapters/browser-http";
import { browserLoginsApi, type BrowserWindowProof } from "../adapters/browser-logins-api";
import type { BrowserProfileScope } from "../types";
import type { BrowserLoginImportFailure } from "./browser-login-import";
import { browserKeys } from "./query-keys";

export function loginImportFailure(error: unknown): BrowserLoginImportFailure | undefined {
  if (!error) return undefined;
  if (error instanceof BrowserApiError) return { code: error.code, message: error.message };
  return { code: "browser_failed", message: error instanceof Error ? error.message : "" };
}

export const browserLoginQueries = {
  status: (scope: BrowserProfileScope, interval: number | false = false) =>
    queryOptions({
      queryKey: browserKeys.loginImport(scope),
      queryFn: ({ signal }) => browserLoginsApi.status(scope, signal),
      refetchInterval: query => (query.state.data?.state === "importing" ? 1_200 : interval),
      retry: false,
    }),
  /**
   * It has no automatic start, because only a click of the operator can read Chrome. A surface keeps
   * its own answer, so the operator chooses the Chrome profile on the surface of the click.
   */
  sources: (scope: BrowserProfileScope, surface: string, proof: () => BrowserWindowProof) =>
    queryOptions({
      queryKey: browserKeys.loginImportSources(scope, surface),
      queryFn: ({ signal }) => browserLoginsApi.sources(scope, proof(), signal),
      enabled: false,
      gcTime: 0,
      retry: false,
    }),
  /**
   * Each opening of the dialog reads its own list, because an import changes the stored choice. The
   * list does not change while the operator reads it.
   */
  sites: (
    scope: BrowserProfileScope,
    dialog: { surface: string; opening: number },
    source: string,
    proof: () => BrowserWindowProof
  ) =>
    queryOptions({
      queryKey: browserKeys.loginImportSites(scope, dialog.surface, dialog.opening, source),
      queryFn: ({ signal }) => browserLoginsApi.sites(scope, source, proof(), signal),
      enabled: Boolean(source),
      gcTime: 0,
      staleTime: Infinity,
      retry: false,
    }),
  operation: (scope: BrowserProfileScope, id: string, proof: () => BrowserWindowProof) =>
    queryOptions({
      queryKey: browserKeys.loginImportOperation(scope, id),
      queryFn: ({ signal }) => browserLoginsApi.operation(scope, id, proof(), signal),
      enabled: Boolean(id),
      // The daemon can restart during an import, so a read that fails does not end the wait.
      refetchInterval: ({ state }) =>
        operationWaits(state.data?.result, state.error) ? 1_000 : false,
      retry: false,
    }),
};

/** A refusal is final. A failed connection is not. */
export function operationWaits(result: string | undefined, error: Error | null) {
  const refused = error instanceof BrowserApiError && error.status >= 400 && error.status < 500;
  return !refused && (result === undefined || result === "running");
}
