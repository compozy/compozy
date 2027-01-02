import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { Button } from "@compozy/ui";

import type { ComputerSessionsSource } from "../../hooks/use-computer-sessions-sources";
import { useListArchiveStopped } from "../../hooks/use-list-archive-stopped";
import type { useSessionListBulkSelection } from "../../hooks/use-session-list-bulk-selection";
import type { SessionListViewModel } from "../../hooks/use-session-list-view";
import type { SessionViewOptionsMenuProps } from "../session-view-options-menu";
import { AlwaysOnCreateMenu } from "../always-on/always-on-create-menu";
import { SessionListSelectionBar } from "./session-list-selection-bar";
import { useSessionListViewFilter } from "../../hooks/use-session-list-view-filter";
import { SessionListFilterButton } from "./session-list-filter";
import { SessionListToolbar } from "./session-list-toolbar";
import type { AlwaysOnScopeSignal } from "../../lib/always-on-scope";

/** The list's toolbar, or the selection bar while a bulk selection is open. */
export function SessionListControls({
  bulk,
  view,
  onNewSession,
  onNewFolder,
  newFolderUnavailable,
  computerLayout,
  laterCount,
  pinnedCount,
  alwaysOnAgents,
  archiveStoppedDisabled = false,
  archiveStoppedSource,
  disableAlwaysOnCreate = false,
  testIdPrefix,
}: {
  bulk: ReturnType<typeof useSessionListBulkSelection>;
  view: SessionListViewModel;
  onNewSession: () => void;
  onNewFolder?: () => void;
  newFolderUnavailable: string | null;
  computerLayout?: SessionViewOptionsMenuProps["computerLayout"];
  laterCount?: number;
  pinnedCount?: number;
  alwaysOnAgents?: AlwaysOnScopeSignal;
  archiveStoppedDisabled?: boolean;
  archiveStoppedSource?: ComputerSessionsSource | null;
  disableAlwaysOnCreate?: boolean;
  testIdPrefix: string;
}) {
  const filter = useSessionListViewFilter(view);
  const archiveStopped = useListArchiveStopped(view, {
    disabled: archiveStoppedDisabled,
    source: archiveStoppedSource,
  });
  const labelOptions =
    view.labelView && view.setLabelView && view.labelSources && !view.labelSources.allUnsupported
      ? {
          facets: view.labelSources.facets,
          sortGroup: view.labelView.sortGroup,
          // The Pinned shelf reads in the window's sort: the daemon refuses a label sort with pins.
          onSortGroupChange:
            view.shelf === "pinned"
              ? undefined
              : (sortGroup: typeof view.labelView.sortGroup) =>
                  view.setLabelView!({ ...view.labelView!, sortGroup }),
          groupByGroup: view.labelView.groupBy,
          onGroupByGroupChange: (groupBy: typeof view.labelView.groupBy) =>
            view.setLabelView!({ ...view.labelView!, groupBy }),
        }
      : undefined;
  return bulk.active ? (
    <SessionListSelectionBar {...bulk.bar} testIdPrefix={testIdPrefix} />
  ) : (
    <>
      <SessionListToolbar
        shelf={view.shelf}
        laterCount={laterCount ?? view.laterCount}
        pinnedCount={pinnedCount}
        alwaysOnAgents={alwaysOnAgents}
        sort={view.sort}
        groupBy={view.groupBy}
        groupByOptions={view.groupByOptions}
        labelOptions={labelOptions}
        onShelfChange={view.setShelf}
        onSortChange={view.setSort}
        onGroupByChange={view.setGroupBy}
        showEmptyProjects={view.showEmptyProjects}
        onShowEmptyProjectsChange={view.setShowEmptyProjects}
        filter={<SessionListFilterButton {...filter} testIdPrefix={testIdPrefix} />}
        foldAll={view.foldAll}
        onFoldAllChange={view.setFoldAll}
        onNewSession={onNewSession}
        onNewFolder={onNewFolder}
        newFolderUnavailable={newFolderUnavailable}
        computerLayout={computerLayout}
        alwaysOn={
          view.alwaysOn && view.setAlwaysOn
            ? { value: view.alwaysOn, onValueChange: view.setAlwaysOn }
            : undefined
        }
        createMenu={
          <AlwaysOnCreateMenu
            newFolderUnavailable={newFolderUnavailable}
            onNewFolder={onNewFolder}
            onNewSession={onNewSession}
            alwaysOn={
              !disableAlwaysOnCreate && view.focusedWorkspaceId
                ? { place: view.focusedWorkspaceId, name: view.focusedScopeName }
                : null
            }
            testId={testIdPrefix}
            variant="quiet"
          />
        }
        archiveStopped={archiveStopped}
        testIdPrefix={testIdPrefix}
      />
      {view.sortNote ? (
        <p className="px-3 pb-1 text-micro text-subtle" data-testid={`${testIdPrefix}-sort-note`}>
          {view.sortNote}
        </p>
      ) : null}
    </>
  );
}

/** The flat catalog's footer: Load more and a retry for a failed read. */
export function SessionListCatalogNavigation({
  catalog,
}: {
  catalog: Pick<
    NonNullable<SessionListViewModel["catalog"]>,
    "paging" | "hasMore" | "loadMore" | "failed" | "sessions" | "retry"
  >;
}) {
  const locale = useLocale();

  const showRetry = catalog.failed && catalog.sessions.length > 0;
  if (!catalog.paging && !catalog.hasMore && !showRetry) return null;
  return (
    <div className="flex items-center justify-between gap-2 px-2 py-2">
      <div className="flex items-center gap-2">
        {catalog.hasMore && !showRetry ? (
          <Button
            type="button"
            variant="ghost"
            size="sm"
            className="aria-disabled:cursor-not-allowed aria-disabled:opacity-50"
            aria-disabled={catalog.paging || undefined}
            onClick={() => {
              if (!catalog.paging) catalog.loadMore();
            }}
          >
            {m.session_sidebar_load_more({}, { locale })}
          </Button>
        ) : null}
        {catalog.paging ? (
          <span role="status" className="text-micro text-subtle">
            {m.session_sidebar_loading_sessions_2({}, { locale })}
          </span>
        ) : null}
      </div>
      {/* An empty failed list already states the failure with its one Retry above. */}
      {showRetry ? (
        <Button type="button" variant="ghost" size="sm" onClick={catalog.retry}>
          {m.session_sidebar_retry_loading_sessions({}, { locale })}
        </Button>
      ) : null}
    </div>
  );
}
