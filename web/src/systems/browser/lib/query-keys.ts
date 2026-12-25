import { computerQueryKey } from "@/lib/computer-scope";
import type {
  BrowserScope,
  BrowserProfileScope,
  BrowserFacetFilters,
  BrowserJournalFilters,
  BrowserLogFilters,
  BrowserThumbnailWidth,
} from "../types";

const profileRoot = (scope: BrowserProfileScope) =>
  computerQueryKey(scope.computerId, "browser", scope.profile ?? "");
const root = (scope: BrowserScope) =>
  [...profileRoot(scope), "workspace", scope.workspaceId] as const;
const tabs = (scope: BrowserScope) => [...root(scope), "tabs"] as const;

export const browserKeys = {
  profile: profileRoot,
  all: root,
  pdf: (s: BrowserScope, tab: string, doc: string) => [...root(s), "pdf", tab, doc] as const,
  facets: (s: BrowserScope, filters: BrowserFacetFilters = {}) =>
    [...root(s), "facets", filters] as const,
  recentVisits: (s: BrowserProfileScope) => [...profileRoot(s), "recent-visits"] as const,
  downloads: (s: BrowserScope, tab: string) => [...root(s), "downloads", tab] as const,
  thumbnail: (s: BrowserScope, id: string, width: BrowserThumbnailWidth) =>
    [...root(s), "thumbnail", id, width] as const,
  artifact: (s: BrowserScope, id: string) => [...root(s), "artifact", id] as const,
  engine: (s: BrowserProfileScope) => [...profileRoot(s), "engine"] as const,
  /** Every list and count of a workspace. */
  tabs,
  /** One list: a single Browser when `home` is set (empty = the workspace Browser), else all. */
  tabList: (s: BrowserScope, home?: string) => [...tabs(s), "list", home ?? null] as const,
  /** The tabs of one Browser that can still return. */
  closedTabs: (s: BrowserScope, home: string) => [...tabs(s), "closed", home] as const,
  counts: (s: BrowserScope) => [...tabs(s), "counts"] as const,
  tab: (s: BrowserScope, id: string) => [...root(s), "tab", id] as const,
  profiles: (s: BrowserProfileScope) => [...profileRoot(s), "profiles"] as const,
  clearPreview: (s: BrowserProfileScope, id: string) =>
    [...profileRoot(s), "clear-preview", id] as const,
  loginImport: (s: BrowserProfileScope) => [...profileRoot(s), "login-import", "status"] as const,
  loginImportSources: (s: BrowserProfileScope, surface: string, browser: string) =>
    [...profileRoot(s), "login-import", "sources", surface, browser] as const,
  loginImportSites: (
    s: BrowserProfileScope,
    surface: string,
    opening: number,
    source: { browser: string; profile: string }
  ) => [...profileRoot(s), "login-import", "sites", surface, opening, source] as const,
  loginImportOperation: (s: BrowserProfileScope, id: string) =>
    [...profileRoot(s), "login-import", "operation", id] as const,
  policies: (s: BrowserProfileScope) => [...profileRoot(s), "policies"] as const,
  servers: (s: BrowserScope) => [...root(s), "servers"] as const,
  /** Every sign-in request of a workspace, alone or listed. */
  logins: (s: BrowserScope) => [...root(s), "login"] as const,
  login: (s: BrowserScope, tab: string, id: string) => [...root(s), "login", tab, id] as const,
  /** Apart from `login`, because an older answer of that key can still say that the request waits. */
  loginAfterImport: (s: BrowserScope, tab: string, id: string) =>
    [...root(s), "login", tab, id, "after-import"] as const,
  /** Without a session, the pending requests of every session. */
  pendingLogins: (s: BrowserScope, session?: string) =>
    [...root(s), "login", "pending", ...(session === undefined ? [] : [session])] as const,
  journal: (s: BrowserScope, filters: BrowserJournalFilters) =>
    [...root(s), "journal", filters] as const,
  logs: (s: BrowserScope, tab: string, filters: BrowserLogFilters) =>
    [...root(s), "logs", tab, filters] as const,
};
