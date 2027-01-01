import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
/**
 * The session list's main area and footer: the Filter's empty state, the multi-computer body or
 * the one-computer body, then the totals and the selection's folders.
 */
import { Ban } from "@compozy/ui/icons";
import { use, type ReactNode } from "react";

import { ScopedComputerError } from "@/systems/computers";

import { SessionListMessageStatusContext } from "../../contexts/session-list-message-status-context-value";
import type { SessionListGroupSelection } from "../../contexts/session-list-group-selection-context-value";
import type { ComputerSessionsSource } from "../../hooks/use-computer-sessions-sources";
import type { useSessionListBulkSelection } from "../../hooks/use-session-list-bulk-selection";
import type { useSessionListComputers } from "../../hooks/use-session-list-computers";
import type { SessionFolderDialogState } from "../../hooks/use-session-list-folder-layout";
import type { SessionListViewModel } from "../../hooks/use-session-list-view";
import { DEFAULT_SESSION_LIST_FILTERS } from "../../lib/session-list-filter";
import { sessionListNoMatchMessage, type SessionListShelf } from "../../lib/session-list-shelf";
import type { SessionListComputerLayout } from "../../lib/session-list-preferences";
import type { WorkspaceFolderPayload } from "../../types";
import { ArchivedCleanup } from "./archived-cleanup";
import {
  SessionListMultiComputerBody,
  SessionListSingleBody,
  type SessionListSingleBodyProps,
} from "./session-list-body";
import {
  listComputerCounts,
  scopedUncountedNames,
  selectFacetStatusNotices,
} from "./session-list-computer-counts";
import { SessionListComputerNote } from "./session-list-computer-note";
import { SessionListFilterEmpty } from "./session-list-filter";
import { SessionListSelectionFolders } from "./session-list-selection-folders";
import { SessionListTotals } from "./session-list-totals";

type MultiComputerListState = ReturnType<typeof useSessionListComputers>;
type BulkSelection = ReturnType<typeof useSessionListBulkSelection>;

/** Which computers the list shows, as the toolbar resolved them. */
export interface SessionListComputerView {
  isRemoteOrMulti: boolean;
  scopedRemoteSource: ComputerSessionsSource | null;
  computersLayout: SessionListComputerLayout;
}

export interface SessionListMainProps {
  /** Server totals say nothing matches the Filter on any computer in view. */
  filterMatchesNothing: boolean;
  multi: MultiComputerListState | null;
  computers: SessionListComputerView;
  /** The one-computer body's props, which the multi-computer body shares. */
  body: SessionListSingleBodyProps & {
    bulk: BulkSelection;
    groupSelection: SessionListGroupSelection;
  };
  search: string;
  projectFolderDialog: SessionFolderDialogState<WorkspaceFolderPayload>;
  onOpenComputerDetails?: (computerId: string) => void;
}

/**
 * The Filter leaves no title in the list. With a text, a message can still have it, so the end of
 * the list stays, and the empty state waits for the messages. On the Always-on shelf an older
 * computer's note stays above it: that computer was never read (US-002 EC-2).
 */
function SessionListFilteredOut({
  notes,
  search,
  shelf,
  searchTail,
  onClear,
  testIdPrefix,
}: {
  notes: ReactNode;
  search: string;
  shelf: SessionListShelf;
  searchTail: ReactNode;
  onClear: () => void;
  testIdPrefix: string;
}) {
  const locale = useLocale();
  const messages = use(SessionListMessageStatusContext);
  const shelfNotes = shelf === "always_on" ? notes : null;
  if (search.trim() === "") {
    return (
      <>
        {shelfNotes}
        <SessionListFilterEmpty onClear={onClear} testIdPrefix={testIdPrefix} />
      </>
    );
  }
  return (
    <div
      className="flex min-h-0 flex-1 flex-col gap-1 overflow-y-auto scroll-pt-10 px-2"
      data-session-list-scroll
    >
      {shelfNotes}
      {messages === "off" || messages === "none" ? (
        <SessionListFilterEmpty
          onClear={onClear}
          testIdPrefix={testIdPrefix}
          title={sessionListNoMatchMessage(shelf, search, locale)}
        />
      ) : null}
      {searchTail}
    </div>
  );
}

/** The one computer in view is one the Always-on shelf never reads (US-002 EC-2). */
function scopedSourceOmitted(
  multi: MultiComputerListState,
  scoped: ComputerSessionsSource | null
): boolean {
  return scoped !== null && multi.alwaysOnOmitted.some(item => item.id === scoped.key);
}

export function SessionListMain({
  filterMatchesNothing,
  multi,
  computers,
  body,
  search,
  projectFolderDialog,
  onOpenComputerDetails,
}: SessionListMainProps) {
  const { view, testIdPrefix, pinnedSection } = body;
  if (filterMatchesNothing) {
    return (
      <SessionListFilteredOut
        notes={pinnedSection}
        onClear={() => {
          view.setListFilters(DEFAULT_SESSION_LIST_FILTERS);
          view.clearLabelFilters?.();
        }}
        search={search}
        searchTail={body.searchAll}
        shelf={view.shelf}
        testIdPrefix={testIdPrefix}
      />
    );
  }
  if (!computers.isRemoteOrMulti || !multi) return <SessionListSingleBody {...body} />;
  const { scopedRemoteSource } = computers;
  if (scopedSourceOmitted(multi, scopedRemoteSource)) {
    // The one computer in view cannot serve the Always-on shelf: its note stands alone.
    return (
      <div
        className="flex min-h-0 flex-1 flex-col gap-1 overflow-y-auto scroll-pt-10 px-2"
        data-session-list-scroll
      >
        {pinnedSection}
      </div>
    );
  }
  return (
    <SessionListMultiComputerBody
      bulk={body.bulk}
      collapsedThreads={body.collapsedThreads}
      computersLayout={computers.computersLayout}
      currentSessionId={body.currentSessionId}
      filtering={body.filtering}
      groupSelection={body.groupSelection}
      localLens={multi.localLens}
      onNewSession={body.onNewSession}
      onOpenComputerDetails={onOpenComputerDetails}
      onProjectFolderDialog={body.onProjectFolderDialog}
      onSelectSession={body.onSelectSession}
      onThreadBranchChange={body.onThreadBranchChange}
      pinnedSection={pinnedSection}
      projectFolderDialog={scopedRemoteSource ? projectFolderDialog : undefined}
      scope={multi.dataScope}
      scopedSource={scopedRemoteSource}
      search={search}
      searchAll={body.searchAll}
      sessionActions={body.sessionActions}
      sources={multi.computerSources.sources}
      subagentThreads={body.subagentThreads}
      testIdPrefix={testIdPrefix}
      view={view}
    />
  );
}

/** The totals, the archive's cleanup and the selection's folders under the list. */
export function SessionListFooter({
  view,
  multi,
  scopedRemoteSource,
  bulk,
  testIdPrefix,
}: {
  view: SessionListViewModel;
  multi: MultiComputerListState | null;
  scopedRemoteSource: ComputerSessionsSource | null;
  bulk: BulkSelection;
  testIdPrefix: string;
}) {
  const locale = useLocale();

  const { effectiveTotals } = listComputerCounts(view, multi, scopedRemoteSource);
  const multiVisible = multi?.multiComputerVisible === true;
  const oneLocalComputer = !multiVisible && scopedRemoteSource === null;
  const uncountedNames = scopedUncountedNames(multi, scopedRemoteSource);
  const facetNotices = selectFacetStatusNotices(multi, scopedRemoteSource);
  const hasFacetNotices = facetNotices.failed.length > 0 || facetNotices.denied.length > 0;
  return (
    <>
      {hasFacetNotices ? (
        <div
          className="flex flex-col gap-1 px-2 pb-1"
          data-testid={`${testIdPrefix}-label-facet-notices`}
          role="region"
          aria-label={m.session_sidebar_label_count_status({}, { locale })}
        >
          {facetNotices.failed.map(item => (
            <div
              key={`facet-failed:${item.sourceKey}`}
              data-testid={`${testIdPrefix}-label-facet-failed-${item.computerId}${item.profileId ? `-${item.profileId}` : ""}`}
            >
              <ScopedComputerError
                className="mx-1"
                computerId={item.computerId}
                computerName={item.name}
                onRetry={item.retry}
              />
            </div>
          ))}
          {facetNotices.denied.map(item => (
            <SessionListComputerNote
              key={`facet-denied:${item.sourceKey}`}
              icon={Ban}
              testId={`${testIdPrefix}-label-facet-denied-${item.computerId}${item.profileId ? `-${item.profileId}` : ""}`}
              tone="warning"
            >
              {m.session_sidebar_label_access_on({}, { locale })} {item.name}{" "}
              {m.session_sidebar_was_denied_its_sessions_are_hidden_from_this({}, { locale })}
            </SessionListComputerNote>
          ))}
        </div>
      ) : null}
      <SessionListTotals
        totals={effectiveTotals}
        uncountedNames={uncountedNames}
        testIdPrefix={testIdPrefix}
      />
      {oneLocalComputer ? <ArchivedCleanup view={view} testIdPrefix={testIdPrefix} /> : null}
      {bulk.folderMove ? (
        <SessionListSelectionFolders folders={bulk.folderMove} active={bulk.active} />
      ) : null}
    </>
  );
}
