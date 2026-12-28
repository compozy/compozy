/**
 * The session search surface, gathered for the public barrel.
 *
 * The search hooks, the catalog scope filters and the search components travel
 * together, so the barrel names them as one group instead of listing each one.
 */
export { useSessionSearch } from "./hooks/use-session-search";
export { useSessionSearchCounts, type SessionSearchCount } from "./hooks/use-session-search-counts";
export {
  useSessionSearchPreview,
  type SessionSearchPreviewModel,
  type SessionSearchPreviewTarget,
} from "./hooks/use-session-search-preview";
export { useSessionListAgentOptions } from "./hooks/use-session-list-filter-sources";
export * from "./components/session-search";
export { sessionCatalogScopedFilters } from "./lib/session-catalog-scope";
export type {
  SessionSearchComputer,
  SessionSearchMessageRow,
  SessionSearchResults,
  SessionSearchSessionRow,
  SessionSearchTargetRow,
} from "./hooks/use-session-search";
