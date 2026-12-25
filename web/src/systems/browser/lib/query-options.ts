import { infiniteQueryOptions, queryOptions } from "@tanstack/react-query";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { BrowserApiError } from "../adapters/browser-http";
import { browserApi as api } from "../adapters/browser-api";
import { browserLoginsApi, type BrowserWindowProof } from "../adapters/browser-logins-api";
import type {
  BrowserScope,
  BrowserProfileScope,
  BrowserFacetFilters,
  BrowserJournalFilters,
  BrowserLogFilters,
  BrowserThumbnailWidth,
} from "../types";
import { browserDesktopBridge } from "./browser-desktop";
import type { BrowserLoginImportFailure } from "./browser-login-import";
import { keepNewerTabPages } from "./query-catalog";
import { browserKeys as keys } from "./query-keys";

/** Rereads lists only while their catalog stream is down (`useBrowserCatalogStream`). */
export const BROWSER_RECOVERY_INTERVAL_MS = 30_000;
const recoveryInterval = BROWSER_RECOVERY_INTERVAL_MS;
export function browserFeatureUnavailable(error: unknown) {
  return error instanceof BrowserApiError && error.status === 501;
}

function journalRecovery(query: { state: { error: unknown } }) {
  return browserFeatureUnavailable(query.state.error) ? false : recoveryInterval;
}

/** About 30 s. After that, the operator decides when to try again. */
const appConnectAttempts = 16;

/** The app connects some moments after this window loads. Before that, it cannot show a page. */
function appConnects({ computerId }: BrowserScope, error: unknown) {
  return (
    error instanceof BrowserApiError &&
    error.desktopCause === "not_connected" &&
    !isRemoteComputerId(computerId) &&
    Boolean(browserDesktopBridge())
  );
}

const active = (scope: BrowserScope) => Boolean(scope.workspaceId.trim());
const onDesktop = (scope: BrowserProfileScope) =>
  !isRemoteComputerId(scope.computerId) && Boolean(browserDesktopBridge());
export function desktopDisconnected(scope: BrowserProfileScope, connected?: boolean) {
  return connected === false && onDesktop(scope);
}

export const browserQueries = {
  pdf: (scope: BrowserScope, tab: string, doc: string) =>
    queryOptions({
      queryKey: keys.pdf(scope, tab, doc),
      queryFn: ({ signal }) => api.pdf(scope, tab, doc, signal),
      enabled: active(scope) && Boolean(tab && doc),
      gcTime: 0,
      staleTime: Infinity,
      retry: false,
    }),
  facets: (scope: BrowserScope, filters: BrowserFacetFilters = {}) =>
    queryOptions({
      queryKey: keys.facets(scope, filters),
      queryFn: ({ signal }) => api.facets(scope, filters, signal),
      refetchInterval: journalRecovery,
      retry: false,
      enabled: active(scope),
    }),
  recentVisits: (scope: BrowserProfileScope) =>
    queryOptions({
      queryKey: keys.recentVisits(scope),
      queryFn: ({ signal }) => api.recentVisits(scope, signal),
      refetchInterval: journalRecovery,
      retry: false,
    }),
  downloads: (scope: BrowserScope, tab: string) =>
    queryOptions({
      queryKey: keys.downloads(scope, tab),
      queryFn: ({ signal }) => api.downloads(scope, tab, signal),
      enabled: active(scope) && Boolean(tab),
    }),
  thumbnail: (scope: BrowserScope, id: string, width: BrowserThumbnailWidth) =>
    queryOptions({
      queryKey: keys.thumbnail(scope, id, width),
      queryFn: ({ signal }) => api.thumbnail(scope, id, width, signal),
      enabled: active(scope) && Boolean(id),
      gcTime: 5 * 60_000,
      staleTime: Infinity,
      retry: false,
    }),
  artifact: (scope: BrowserScope, id: string) =>
    queryOptions({
      queryKey: keys.artifact(scope, id),
      queryFn: ({ signal }) => api.artifact(scope, id, signal),
      enabled: active(scope) && Boolean(id),
      gcTime: 0,
      staleTime: Infinity,
      retry: false,
    }),
  engine: (scope: BrowserProfileScope) =>
    queryOptions({
      queryKey: keys.engine(scope),
      queryFn: ({ signal }) => api.status(scope, signal),
      refetchInterval: query => {
        const status = query.state.data;
        if (status?.engine.state === "installing") return 1200;
        // An older daemon does not report the connection.
        if (status?.desktop_bridge === undefined || !onDesktop(scope)) return false;
        // No event reports a lost connection, so a healthy one also needs a regular read.
        return status.desktop_bridge ? 10_000 : 2000;
      },
    }),
  counts: (scope: BrowserScope) =>
    queryOptions({
      queryKey: keys.counts(scope),
      queryFn: ({ signal }) => api.list(scope, { limit: 1 }, signal),
      structuralSharing: keepNewerTabPages,
      retry: false,
      enabled: active(scope),
    }),
  tabs: (scope: BrowserScope, home?: string) =>
    infiniteQueryOptions({
      queryKey: keys.tabList(scope, home),
      queryFn: ({ signal, pageParam }) =>
        api.list(scope, { cursor: pageParam, limit: 100, session_id: home }, signal),
      initialPageParam: "",
      getNextPageParam: page => page.next_cursor || undefined,
      structuralSharing: keepNewerTabPages,
      enabled: active(scope),
    }),
  closedTabs: (scope: BrowserScope, home: string) =>
    queryOptions({
      queryKey: keys.closedTabs(scope, home),
      queryFn: ({ signal }) =>
        api.list(scope, { closed: true, limit: 5, session_id: home }, signal),
      structuralSharing: keepNewerTabPages,
      // The aggregate has no list of closed tabs.
      enabled: active(scope) && scope.workspaceId !== "global",
      retry: false,
    }),
  tab: (scope: BrowserScope, id: string) =>
    queryOptions({
      queryKey: keys.tab(scope, id),
      queryFn: ({ signal }) => api.get(scope, id, signal),
      enabled: active(scope) && Boolean(id),
      retry: (failures, error) => failures < appConnectAttempts && appConnects(scope, error),
      retryDelay: failures => Math.min(2_000, 250 * 2 ** failures),
    }),
  clearPreview: (scope: BrowserProfileScope, id: string) =>
    queryOptions({
      queryKey: keys.clearPreview(scope, id),
      queryFn: ({ signal }) => api.previewProfileClear(scope, id, signal),
      enabled: Boolean(id),
      refetchOnMount: "always",
      gcTime: 0,
      retry: false,
    }),
  profiles: (scope: BrowserProfileScope) =>
    queryOptions({
      queryKey: keys.profiles(scope),
      queryFn: ({ signal }) => api.profiles(scope, signal),
    }),
  servers: (scope: BrowserScope) =>
    queryOptions({
      queryKey: keys.servers(scope),
      queryFn: ({ signal }) => api.servers(scope, signal),
      enabled: active(scope),
      refetchInterval: 15000,
    }),
  policies: (scope: BrowserProfileScope) =>
    queryOptions({
      queryKey: keys.policies(scope),
      queryFn: ({ signal }) => api.vaultPolicies(scope, signal),
    }),
  login: (scope: BrowserScope, tab: string, id: string) =>
    queryOptions({
      queryKey: keys.login(scope, tab, id),
      queryFn: ({ signal }) => api.getLogin(scope, tab, id, signal),
      enabled: active(scope) && Boolean(tab && id),
    }),
  /** A sign-in request, read after an import for it ended. */
  loginAfterImport: (scope: BrowserScope, tab: string, id: string) =>
    queryOptions({
      queryKey: keys.loginAfterImport(scope, tab, id),
      queryFn: ({ signal }) => api.getLogin(scope, tab, id, signal),
      enabled: active(scope) && Boolean(tab && id),
      gcTime: 0,
    }),
  pendingLogins: (scope: BrowserScope, sessionId: string) =>
    queryOptions({
      queryKey: keys.pendingLogins(scope, sessionId),
      queryFn: ({ signal }) => api.pendingLogins(scope, sessionId, signal),
      enabled: active(scope) && Boolean(sessionId),
      retry: false,
    }),
  journal: (scope: BrowserScope, filters: BrowserJournalFilters = {}) =>
    infiniteQueryOptions({
      queryKey: keys.journal(scope, filters),
      queryFn: ({ signal, pageParam }) =>
        api.journal(scope, { ...filters, cursor: pageParam }, signal),
      initialPageParam: "",
      getNextPageParam: page => page.next_cursor || undefined,
      refetchInterval: journalRecovery,
      enabled: active(scope),
    }),
  logs: (scope: BrowserScope, tab: string, filters: BrowserLogFilters = {}) =>
    queryOptions({
      queryKey: keys.logs(scope, tab, filters),
      queryFn: ({ signal }) => api.logs(scope, tab, filters, signal),
      enabled: active(scope) && Boolean(tab),
      refetchInterval: 10_000,
    }),
};

export function loginImportFailure(error: unknown): BrowserLoginImportFailure | undefined {
  if (!error) return undefined;
  if (error instanceof BrowserApiError) return { code: error.code, message: error.message };
  return { code: "browser_failed", message: error instanceof Error ? error.message : "" };
}

export const browserLoginQueries = {
  status: (scope: BrowserProfileScope, interval: number | false = false) =>
    queryOptions({
      queryKey: keys.loginImport(scope),
      queryFn: ({ signal }) => browserLoginsApi.status(scope, signal),
      refetchInterval: query => (query.state.data?.state === "importing" ? 1_200 : interval),
      retry: false,
    }),
  /**
   * It has no automatic start, because only a click of the operator can read a browser. A surface
   * keeps its own answer, so the operator chooses the profile on the surface of the click.
   */
  sources: (
    scope: BrowserProfileScope,
    surface: string,
    browser: string,
    proof: () => BrowserWindowProof
  ) =>
    queryOptions({
      queryKey: keys.loginImportSources(scope, surface, browser),
      queryFn: ({ signal }) => browserLoginsApi.sources(scope, browser, proof(), signal),
      enabled: false,
      gcTime: 0,
      staleTime: 0,
      retry: false,
    }),
  /**
   * Each opening of the dialog reads its own list, because an import changes the stored choice. The
   * list does not change while the operator reads it.
   */
  sites: (
    scope: BrowserProfileScope,
    dialog: { surface: string; opening: number },
    source: { browser: string; profile: string },
    proof: () => BrowserWindowProof
  ) =>
    queryOptions({
      queryKey: keys.loginImportSites(scope, dialog.surface, dialog.opening, source),
      queryFn: ({ signal }) => browserLoginsApi.sites(scope, source, proof(), signal),
      enabled: Boolean(source.profile),
      gcTime: 0,
      staleTime: Infinity,
      retry: false,
    }),
  operation: (scope: BrowserProfileScope, id: string, proof: () => BrowserWindowProof) =>
    queryOptions({
      queryKey: keys.loginImportOperation(scope, id),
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
