import {
  type InfiniteData,
  type UseInfiniteQueryResult,
  type UseQueryResult,
} from "@tanstack/react-query";
import {
  isSessionLabelUnsupportedError,
  SessionLabelApiError,
} from "../adapters/session-labels-api";
import type { SessionLabelCatalogResponse, SessionLabelPayload } from "../lib/session-labels-types";
function isForbiddenCatalogError(err: unknown): boolean {
  return (
    err instanceof SessionLabelApiError &&
    (err.status === 403 || err.labelCode === "session_label_forbidden")
  );
}

export function deriveLabelCatalogView(
  activeQuery: UseQueryResult<SessionLabelCatalogResponse>,
  archivedQuery: UseInfiniteQueryResult<InfiniteData<SessionLabelCatalogResponse>>,
  includeArchived: boolean
) {
  const archivedUnsupported =
    includeArchived && isSessionLabelUnsupportedError(archivedQuery.error);
  const archivedForbidden = includeArchived && isForbiddenCatalogError(archivedQuery.error);
  const archivedError = includeArchived && archivedQuery.isError ? archivedQuery.error : null;
  const unsupported = isSessionLabelUnsupportedError(activeQuery.error) || archivedUnsupported;
  const forbidden = isForbiddenCatalogError(activeQuery.error) || archivedForbidden;

  const activeGroups = forbidden || activeQuery.isError ? [] : (activeQuery.data?.groups ?? []);
  const activeLabels = forbidden || activeQuery.isError ? [] : (activeQuery.data?.labels ?? []);
  const archivedLabels: SessionLabelPayload[] =
    !includeArchived || forbidden || archivedForbidden || archivedQuery.isError
      ? []
      : (archivedQuery.data?.pages.flatMap(page => page.labels) ?? []);

  return {
    catalog: forbidden || activeQuery.isError ? undefined : activeQuery.data,
    groups: activeGroups,
    labels: activeLabels,
    revision: activeQuery.data?.revision ?? "c0",
    archivedLabels,
    archivedError,
    archivedForbidden,
    hasMoreArchived:
      includeArchived &&
      !forbidden &&
      !archivedForbidden &&
      !archivedQuery.isError &&
      archivedQuery.hasNextPage,
    isLoadingArchived: includeArchived && archivedQuery.isLoading,
    isFetchingMoreArchived: includeArchived && archivedQuery.isFetchingNextPage,
    unsupported,
    forbidden,
  };
}
