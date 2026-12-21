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
  tabs,
  counts: (s: BrowserScope) => [...tabs(s), "counts"] as const,
  tab: (s: BrowserScope, id: string) => [...root(s), "tab", id] as const,
  profiles: (s: BrowserProfileScope) => [...profileRoot(s), "profiles"] as const,
  clearPreview: (s: BrowserProfileScope, id: string) =>
    [...profileRoot(s), "clear-preview", id] as const,
  importSources: (s: BrowserProfileScope) => [...profileRoot(s), "import-sources"] as const,
  policies: (s: BrowserProfileScope) => [...profileRoot(s), "policies"] as const,
  servers: (s: BrowserScope) => [...root(s), "servers"] as const,
  login: (s: BrowserScope, tab: string, id: string) => [...root(s), "login", tab, id] as const,
  journal: (s: BrowserScope, filters: BrowserJournalFilters) =>
    [...root(s), "journal", filters] as const,
  logs: (s: BrowserScope, tab: string, filters: BrowserLogFilters) =>
    [...root(s), "logs", tab, filters] as const,
};
