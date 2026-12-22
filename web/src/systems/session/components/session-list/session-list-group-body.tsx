import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { QueryClientContext } from "@tanstack/react-query";
import { scopedCatalogFilters } from "../../hooks/use-session-catalog";
import { withCatalogAncestors } from "../../lib/session-catalog-ancestors";
import { readCachedOfflineThreadsForComputer } from "../../lib/session-offline-catalog";
import { sessionListGroupFilters } from "../../lib/session-list-groups";
import type { SessionThreadBranchChange } from "../../lib/session-thread-branch";
import { use } from "react";

import { Button } from "@compozy/ui";

import { isRemoteComputerId } from "@/lib/computer-scope";
import { useActiveWorkspace } from "@/systems/workspace";

import { SessionListGroupSelectionContext } from "../../contexts/session-list-group-selection-context-value";
import { useSessionCatalog } from "../../hooks/use-session-catalog";
import type { SessionListPartitions } from "../../hooks/use-session-list-partitions";
import { useSessionListGroupThreads } from "../../hooks/use-session-list-group-catalog";
import { useSessionFolders } from "../../hooks/use-session-folders";
import type { SessionLifecycleActionHandlers } from "../../hooks/use-session-lifecycle-actions";
import { useSessionListFolderLayout } from "../../hooks/use-session-list-folder-layout";
import { usePublishSessionListGroupRows } from "../../hooks/use-session-list-group-rows";
import { useSessionListGroups } from "../../hooks/use-session-list-groups";
import type { SessionListViewModel } from "../../hooks/use-session-list-view";
import type { SessionCreateOpenOptions } from "../../lib/session-create-target";
import { sessionListGroupRank, sessionListPairKey } from "../../lib/session-list-group-rows";
import {
  sessionListGroupEmptyMessage,
  type SessionListGroupSpec,
} from "../../lib/session-list-groups";
import { threadVisibleOrder, type SessionThreadModel } from "../../lib/session-list-threads";
import { useSessionListContextThreads } from "../../hooks/use-subagent-context-sessions";
import type { SessionListTarget, SessionPayload } from "../../types";
import { SessionFolderDialogs } from "./session-folder-dialogs";
import { GroupLoadFailure, GroupNote } from "./session-list-group-note";
import { SessionListSections } from "./session-list-sections";
import { SessionGroupRowsSkeleton } from "./session-list-skeleton";
import { SessionListThreadList } from "./session-list-thread-list";
import type { SessionSelectionDrag } from "../../hooks/use-session-list-dnd";
import type { SessionListPair } from "../../lib/session-list-groups";
import type { SessionThreadFoldSet, SessionSubagentFolds } from "../../lib/session-sidebar-scope";
import { sessionListFacetParams } from "../../lib/session-list-filter";

const NO_ROWS: readonly SessionPayload[] = [];

export interface GroupRowProps {
  view: SessionListViewModel;
  filtering: boolean;
  collapsedThreads: SessionThreadFoldSet;
  subagentThreads: SessionSubagentFolds;
  currentSessionId?: string;
  onThreadBranchChange: SessionThreadBranchChange;
  onSelectSession: (session: SessionListTarget) => void;
  /** Opens creation; a group names its folder and the pair that folder belongs to. */
  onNewSession: (options?: SessionCreateOpenOptions) => void;
  sessionActions: SessionLifecycleActionHandlers;
  testIdPrefix: string;
}

/**
 * One group's body. A group whose query is one (workspace, profile) pair reads
 * its own page with that pair's folders and manual order (BR-11). A group that
 * spans pairs — a project under All profiles, or a profile under All projects —
 * splits along the other axis into groups that each are one pair.
 */
export type SessionListSubgroupRenderer = (
  subgroup: SessionListGroupSpec,
  path: readonly number[]
) => React.ReactNode;

export function SessionListGroupBody(
  props: GroupRowProps & {
    group: SessionListGroupSpec;
    path: readonly number[];
    nested?: boolean;
    /** Renders one split subgroup with its own header (owned by the group list). */
    renderSubgroup: SessionListSubgroupRenderer;
  }
) {
  const locale = useLocale();

  if (props.group.offline) return <SessionListOfflineGroupBody {...props} />;
  // An empty group spanning pairs reads nothing: Show empty projects can list every
  // registered project, and each open one would otherwise read its own facets (#1085).
  if (props.group.total === 0 && !props.group.pair) {
    return (
      <div className="pl-2.5">
        <GroupNote>{sessionListGroupEmptyMessage(props.group, props.view.shelf, locale)}</GroupNote>
      </div>
    );
  }
  return props.group.pair ? (
    <SessionListPairGroupBody {...props} />
  ) : (
    <SessionListGroupSplit {...props} />
  );
}

function SessionListOfflineGroupBody({
  group,
  view,
  ...props
}: GroupRowProps & { group: SessionListGroupSpec }) {
  const queryClient = use(QueryClientContext);
  const computerId = group.computerId ?? view.computerId;
  const scoped = computerId
    ? scopedCatalogFilters(
        group.scope,
        sessionListGroupFilters(view, group),
        group.lens,
        computerId,
        group.matchedWorkspaceIds
      )
    : null;
  const rows =
    !computerId || !scoped || scoped.emptyRemoteMatch
      ? NO_ROWS
      : offlineThreadRows(queryClient, computerId, scoped.scoped);
  const { threads } = useSessionListContextThreads(rows, {
    search: view.search ?? "",
    shelf: view.shelf,
    filtering: view.filtering,
  });
  if (rows.length === 0) return null;
  return (
    <SessionListThreadList
      {...props}
      emptyMessage={null}
      ownerOf={view.aggregate ? view.ownerOf : undefined}
      readOnly
      threads={threads}
    />
  );
}

function SessionListGroupSplit({
  group,
  path,
  renderSubgroup,
  ...props
}: GroupRowProps & {
  group: SessionListGroupSpec;
  path: readonly number[];
  renderSubgroup: SessionListSubgroupRenderer;
}) {
  const locale = useLocale();

  const { view } = props;
  const { registeredWorkspaces: localWorkspaces } = useActiveWorkspace();
  const computerId = group.computerId ?? group.pair?.computerId ?? view.computerId;
  const workspaces = isRemoteComputerId(computerId)
    ? (view.workspaces ?? localWorkspaces)
    : localWorkspaces;
  const split = useSessionListGroups({
    groupBy: group.kind === "project" ? "profile" : "project",
    scope: group.scope,
    lens: group.lens,
    workspaces,
    shelf: view.shelf,
    showAutomation: view.listFilters.automation,
    filterParams: { ...sessionListFacetParams(view.listFilters), ...view.placementParams },
    search: view.groupFilters.q,
    worktreeId: view.worktreeId,
    pinned: view.groupFilters.pinned,
    enabled: true,
    computerId,
    matchedWorkspaceIds: group.matchedWorkspaceIds ?? view.matchedWorkspaceIds,
  });
  if (split.error) {
    return (
      <GroupLoadFailure
        retryTestId={`${props.testIdPrefix}-group-${group.key}-retry`}
        onRetry={split.error.retry}
      />
    );
  }
  if (split.loading) return <SessionGroupRowsSkeleton />;
  const subgroups = split.groups.map(subgroup => ({
    ...subgroup,
    key: `${group.key}/${subgroup.key}`,
  }));
  const only = subgroups.length === 1 ? subgroups[0] : undefined;
  // One pair needs no second header: its rows render as the group's own, and
  // keep the tags the group's header does not settle.
  if (only) {
    return (
      <SessionListPairGroupBody
        {...props}
        group={{ ...only, kind: group.kind }}
        path={[...path, 0]}
      />
    );
  }
  if (subgroups.length === 0) {
    return <GroupNote>{sessionListGroupEmptyMessage(group, view.shelf, locale)}</GroupNote>;
  }
  return (
    <div
      className="flex flex-col gap-1 pl-2.5"
      data-testid={`${props.testIdPrefix}-split-${group.key}`}
    >
      {subgroups.map((subgroup, index) => renderSubgroup(subgroup, [...path, index]))}
    </div>
  );
}

function pairGroupReadTarget(group: SessionListGroupSpec, view: SessionListViewModel) {
  return {
    computerId: group.pair?.computerId ?? group.computerId ?? view.computerId,
    readOnly: view.readOnly === true || group.offline === true,
  };
}

function SessionListPairGroupBody({
  group,
  path,
  nested = false,
  ...props
}: GroupRowProps & { group: SessionListGroupSpec; path: readonly number[]; nested?: boolean }) {
  const { view } = props;
  const groupSelection = use(SessionListGroupSelectionContext);
  const { computerId, readOnly } = pairGroupReadTarget(group, view);
  const folders = useSessionFolders({
    workspaceId: group.pair?.workspaceId ?? null,
    profile: group.pair?.profile ?? "",
    enabled: group.pair !== null && !readOnly,
    computerId,
  });
  const { catalog, partitions, threads } = useSessionListGroupThreads(group, view, folders);
  const layout = useSessionListFolderLayout(
    {
      layout: group.pair && !readOnly ? folders.layout : undefined,
      computerId,
      sort: view.sort,
      shelf: view.shelf,
      worktreeId: view.worktreeId,
      catalog,
      partitions: partitions?.pages,
      folderOf: partitions?.folderOf,
    },
    threads,
    props.filtering
  );
  usePublishSessionListGroupRows(
    readOnly ? undefined : groupSelection?.rows,
    `computer:${computerId ?? "local"}:${group.key}`,
    {
      rank: sessionListGroupRank(path),
      computerId,
      sessions: catalog.sessions,
      visibleOrder: threadVisibleOrder(layout.visibleThreads, props.collapsedThreads),
      pair: group.pair,
    }
  );
  if (!partitions && catalog.failed && catalog.sessions.length === 0) {
    // One unreachable group never blanks the list: it states what happened in
    // its own place and offers the one useful action.
    return (
      <GroupLoadFailure
        retryTestId={`${props.testIdPrefix}-group-${group.key}-retry`}
        onRetry={catalog.retry}
      />
    );
  }
  if (!partitions && catalog.loading) return <SessionGroupRowsSkeleton />;
  return (
    <SessionListPairGroupContent
      {...props}
      group={group}
      nested={nested}
      threads={threads}
      folderLayout={layout}
      catalog={catalog}
      partitions={partitions?.pages}
    />
  );
}

function SessionListPairGroupContent({
  group,
  nested,
  threads,
  folderLayout: layout,
  catalog,
  partitions,
  ...props
}: GroupRowProps & {
  group: SessionListGroupSpec;
  nested: boolean;
  threads: SessionThreadModel[];
  folderLayout: ReturnType<typeof useSessionListFolderLayout>;
  catalog: GroupCatalog;
  partitions?: SessionListPartitions;
}) {
  const locale = useLocale();

  const { view } = props;
  const groupSelection = use(SessionListGroupSelectionContext);
  const { computerId, readOnly } = pairGroupReadTarget(group, view);
  const select = (session: SessionListTarget) => {
    if (partitions || !catalog.placeholder) {
      props.onSelectSession(isRemoteComputerId(computerId) ? { ...session, computerId } : session);
    }
  };
  const pair = group.pair;
  const newSessionInFolder = (folderId: string) =>
    props.onNewSession(
      pair
        ? {
            folderId,
            workspaceId: pair.workspaceId,
            profile: pair.profile,
            ...(isRemoteComputerId(computerId) ? { computerId } : {}),
          }
        : { folderId }
    );
  const drag = groupSelection?.drag;
  // A dragged selection moves inside one pair's layout; other groups never take its drop.
  const selectionDrag = selectionDragForPair(drag, pair);
  const empty = sessionListGroupEmptyMessage(group, view.shelf, locale);
  // The grouped dimension is the header: a profile group repeats no owner tag.
  // A split subgroup's own header and its parent's name both axes already.
  const ownerOf = !nested && group.kind === "project" && view.aggregate ? view.ownerOf : undefined;

  const sections = layout.sections;
  const hasSections = groupHasSessionSections(sections);
  return (
    <div className="flex flex-col gap-1 pl-2.5">
      {layout.layout && sections && (partitions || hasSections) ? (
        <>
          <SessionListSections
            ownerOf={ownerOf}
            sections={sections}
            partitions={partitions}
            layout={layout.layout}
            dnd={layout.dnd}
            selectionDrag={selectionDrag}
            orderable={layout.orderable}
            filtering={props.filtering}
            collapsedThreads={props.collapsedThreads}
            subagentThreads={props.subagentThreads}
            collapsedFolders={layout.collapsedFolders}
            currentSessionId={props.currentSessionId}
            onThreadBranchChange={props.onThreadBranchChange}
            onToggleFolder={layout.toggleFolder}
            onSelectSession={select}
            onNewSessionInFolder={newSessionInFolder}
            onFolderDialog={layout.setDialog}
            selection={groupSelection?.selection}
            sessionActions={props.sessionActions}
            testIdPrefix={props.testIdPrefix}
            emptyMessage={hasSections ? empty : null}
          />
          <SessionFolderDialogs
            state={layout.dialog}
            onClose={() => layout.setDialog(null)}
            onCreate={layout.layout.createFolder}
            onRename={layout.layout.renameFolder}
            onDelete={layout.layout.deleteFolder}
          />
        </>
      ) : (
        <GroupThreads
          {...props}
          threads={threads}
          emptyMessage={empty}
          ownerOf={ownerOf}
          onSelectSession={select}
          readOnly={readOnly}
        />
      )}
      <PairGroupFooter
        catalog={catalog}
        emptyMessage={empty}
        hasSections={hasSections}
        partitions={partitions}
      />
    </div>
  );
}

function PairGroupFooter({
  catalog,
  emptyMessage,
  hasSections,
  partitions,
}: {
  catalog: GroupCatalog;
  emptyMessage: string;
  hasSections: boolean;
  partitions?: SessionListPartitions;
}) {
  if (!partitions) return <GroupPager catalog={catalog} />;
  if (hasSections || catalog.loading || catalog.failed) return null;
  return <GroupNote>{emptyMessage}</GroupNote>;
}

function groupHasSessionSections(
  sections: ReturnType<typeof useSessionListFolderLayout>["sections"]
) {
  return Boolean(sections && (sections.folders.length || sections.root.length));
}

type GroupCatalog = ReturnType<typeof useSessionCatalog>;

function GroupThreads({
  threads,
  emptyMessage,
  ownerOf,
  onSelectSession,
  readOnly,
  ...props
}: Omit<GroupRowProps, "onSelectSession"> & {
  threads: SessionThreadModel[];
  emptyMessage: string;
  ownerOf: SessionListViewModel["ownerOf"] | undefined;
  onSelectSession: (session: SessionListTarget) => void;
  readOnly?: boolean;
}) {
  const selection = use(SessionListGroupSelectionContext)?.selection;
  if (threads.length === 0) return <GroupNote>{emptyMessage}</GroupNote>;
  return (
    <SessionListThreadList
      {...props}
      threads={threads}
      ownerOf={ownerOf}
      onSelectSession={onSelectSession}
      selection={readOnly ? undefined : selection}
      readOnly={readOnly}
      emptyMessage={emptyMessage}
    />
  );
}

/** A failed refresh/continuation over loaded rows, and the group's own Load more footer. */
function GroupPager({ catalog }: { catalog: GroupCatalog }) {
  const locale = useLocale();

  const showRetry = catalog.failed && catalog.sessions.length > 0;
  return (
    <>
      {showRetry ? (
        <GroupNote>
          {catalog.loadMoreFailed
            ? m.session_sidebar_couldnt_load_more_sessions({}, { locale })
            : m.session_sidebar_couldnt_refresh_sessions({}, { locale })}{" "}
          <Button type="button" variant="ghost" size="sm" onClick={catalog.retry}>
            {m.session_sidebar_retry({}, { locale })}
          </Button>
        </GroupNote>
      ) : null}
      {catalog.paging || (catalog.hasMore && !showRetry) ? (
        <GroupNote>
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
            <span role="status">{m.session_sidebar_loading_sessions_2({}, { locale })}</span>
          ) : null}
        </GroupNote>
      ) : null}
    </>
  );
}

function selectionDragForPair(
  drag: SessionSelectionDrag | undefined,
  pair: SessionListPair | null
) {
  if (!drag) return undefined;
  return drag.pairKey === null || drag.pairKey === sessionListPairKey(pair) ? drag : undefined;
}

/** An offline computer's cached matches, each under the cached ancestors that hold it. */
function offlineThreadRows(
  ...args: Parameters<typeof readCachedOfflineThreadsForComputer>
): readonly SessionPayload[] {
  const { sessions, ancestors } = readCachedOfflineThreadsForComputer(...args);
  return withCatalogAncestors(sessions, ancestors, row => row);
}
