import { useLocale } from "@compozy/i18n/react";
import type { SessionThreadBranchChange } from "../../lib/session-thread-branch";
import type { ProfileOwner, ProfileOwnerLabel } from "@/systems/profiles";

import { use } from "react";

import { MessagesSquare } from "@compozy/ui/icons";

import { Empty } from "@compozy/ui";

import { cn } from "@/lib/utils";

import type { SessionListLayout } from "../../hooks/use-session-folders";
import type { SessionLifecycleActionHandlers } from "../../hooks/use-session-lifecycle-actions";
import {
  folderDropEdge,
  rowDragged,
  rowDropEdge,
  type SessionDropContainer,
  type SessionListDnd,
  sessionRowNestTarget,
  type SessionSelectionDrag,
} from "../../hooks/use-session-list-dnd";
import {
  type SessionRootLookup,
  useSessionRootLookup,
  useSessionThreadWiring,
  useSharedValue,
} from "../../hooks/use-session-list-row-wiring";
import type { SessionRowSelection } from "../../hooks/use-session-selection";
import {
  MAX_SESSION_LAYOUT_ORDER,
  sessionHasOwnPlacement,
  shiftId,
  type SessionListSections as Sections,
} from "../../lib/session-folders";
import {
  countNeedsYouThreadSessions,
  countRunningThreadSessions,
  countThreadSessions,
  threadCollapsed,
  threadRevealed,
  type SessionThreadModel,
} from "../../lib/session-list-threads";
import type { SessionFolderPayload, SessionListTarget, SessionPayload } from "../../types";
import type { SessionFolderDialogState } from "../../hooks/use-session-list-folder-layout";
import { SessionListFolder } from "./session-list-folder";
import { SessionListCatalogNavigation } from "./session-list-controls";
import { SESSION_LIST_ROOT_FOLDER } from "../../lib/session-list-partitions";
import { sessionListThreadsWithoutExcluded } from "../../lib/session-list-needs-you";
import { SessionListExcludedRowKeysContext } from "../../contexts/session-list-excluded-row-keys-context";
import type {
  SessionListPartitionPage,
  SessionListPartitions,
} from "../../hooks/use-session-list-partitions";
import { SessionGroupRowsSkeleton } from "./session-list-skeleton";
import { GroupLoadFailure } from "./session-list-group-note";
import { SessionListThreadCatalog } from "./session-list-thread-catalog";
import { SessionListThread, type SessionThreadRootLayout } from "./session-list-thread";
import { sessionComputerOf, sessionRowKeyFor } from "../../lib/session-row-ref";
import type {
  SessionFoldSet,
  SessionThreadFoldSet,
  SessionSubagentFolds,
} from "../../lib/session-sidebar-scope";

const NO_IDS: readonly string[] = [];

export interface SessionListSectionsProps {
  ownerOf?: (session: ProfileOwnerLabel) => ProfileOwner;
  sections: Sections;
  partitions?: SessionListPartitions;
  layout: SessionListLayout;
  dnd?: SessionListDnd;
  /** What dragging a selected row carries; selected rows drag alone without it. */
  selectionDrag?: SessionSelectionDrag;
  /** Manual sort is on and no filter narrows the list, so order verbs apply. */
  orderable: boolean;
  /** A filter is active: every surviving folder opens. */
  filtering: boolean;
  collapsedThreads: SessionThreadFoldSet;
  subagentThreads: SessionSubagentFolds;
  collapsedFolders: SessionFoldSet;
  currentSessionId?: string;
  onThreadBranchChange: SessionThreadBranchChange;
  onToggleFolder: (folderId: string) => void;
  onSelectSession: (session: SessionListTarget) => void;
  onNewSessionInFolder?: (folderId: string) => void;
  onFolderDialog: (state: SessionFolderDialogState) => void;
  /** Bulk selection; absent where the list is read-only (grouped lists). */
  selection?: SessionRowSelection;
  sessionActions: SessionLifecycleActionHandlers;
  testIdPrefix: string;
  /** `null` while the Pinned section above holds rows. */
  emptyMessage: string | null;
}

/**
 * The workspace list with folders: folders on top in their manual order, each
 * holding its threads in served order, then the unfoldered root. Only a
 * thread's root row carries folder moves, order verbs, and drag wiring;
 * children always follow their parent.
 */
export function SessionListSections({
  sections: servedSections,
  partitions,
  ownerOf,
  layout,
  dnd,
  selectionDrag,
  orderable,
  filtering,
  collapsedThreads,
  subagentThreads,
  collapsedFolders,
  currentSessionId,
  onThreadBranchChange,
  onToggleFolder,
  onSelectSession,
  onNewSessionInFolder,
  onFolderDialog,
  selection,
  sessionActions,
  testIdPrefix,
  emptyMessage,
}: SessionListSectionsProps) {
  const locale = useLocale();

  // Rows the expanded `Needs you` tab shows leave the sections, so no row renders twice.
  const sections = sectionsWithoutExcluded(servedSections, use(SessionListExcludedRowKeysContext));
  const folderIds = sections.folders.map(section => section.folder.id);
  const roots = useSessionRootLookup(
    new Map(
      [...sections.folders.flatMap(section => section.threads), ...sections.root].map(thread => [
        sessionRowKeyFor(thread.session),
        thread.session,
      ])
    )
  );
  const allFolderIds = layout.folders.map(folder => folder.id);
  const renderThreads = (threads: readonly SessionThreadModel[], folderId: string | null) => {
    const page = partitions?.get(folderId ?? SESSION_LIST_ROOT_FOLDER);
    return (
      <>
        <PartitionStatus
          page={page}
          retryTestId={`${testIdPrefix}-${folderId ? `folder-${folderId}` : "root"}-retry`}
        />

        <SectionThreads
          threads={threads}
          folderId={folderId}
          layout={layout}
          dnd={dnd}
          selectionDrag={selectionDrag}
          orderable={
            orderable &&
            (!page ||
              (page.total === page.sessions.length &&
                !page.loading &&
                !page.failed &&
                !page.hasMore &&
                !page.paging))
          }
          roots={roots}
          ownerOf={ownerOf}
          currentSessionId={currentSessionId}
          collapsedThreads={collapsedThreads}
          subagentThreads={subagentThreads}
          onThreadBranchChange={onThreadBranchChange}
          placeholder={page?.placeholder === true}
          onSelectSession={onSelectSession}
          selection={selection}
          sessionActions={sessionActions}
          testIdPrefix={testIdPrefix}
        />
        {page?.showNavigation ? <SessionListCatalogNavigation catalog={page} /> : null}
      </>
    );
  };
  const moveFolder = (folder: SessionFolderPayload, delta: -1 | 1) =>
    shiftId(allFolderIds, folder.id, delta) ? () => layout.moveFolder(folder.id, delta) : undefined;
  const rootZone = dnd?.rootZone(selectionDrag);
  const rootTarget = dnd?.indicator?.kind === "root";
  const empty =
    sections.folders.length === 0 &&
    sections.root.length === 0 &&
    !partitions?.get(SESSION_LIST_ROOT_FOLDER)?.loading &&
    !partitions?.get(SESSION_LIST_ROOT_FOLDER)?.failed;

  return (
    <>
      {sections.folders.map(section => {
        const { folder } = section;
        const page = partitions?.get(folder.id);
        return (
          <SessionListFolder
            key={folder.id}
            folder={folder}
            count={partitions ? page?.total : countThreadSessions(section.threads)}
            // A collapsed paged folder reads its count only, so the daemon's working count
            // stands in for the rows it does not load (#1926).
            running={
              page?.countOnly ? (page.working ?? 0) : countRunningThreadSessions(section.threads)
            }
            needsYou={
              page?.countOnly
                ? (page.needsYou ?? 0)
                : countNeedsYouThreadSessions(section.threads, locale)
            }
            expanded={page ? !page.countOnly : filtering || !collapsedFolders.has(folder.id)}
            onToggle={() => onToggleFolder(folder.id)}
            onNewSession={onNewSessionInFolder ? () => onNewSessionInFolder(folder.id) : undefined}
            onRename={() => onFolderDialog({ kind: "rename", folder })}
            onDelete={() => onFolderDialog({ kind: "delete", folder })}
            onMoveUp={folderIds.length > 1 ? moveFolder(folder, -1) : undefined}
            onMoveDown={folderIds.length > 1 ? moveFolder(folder, 1) : undefined}
            drag={dnd?.folderHeader(folder.id)}
            dropZone={dnd?.folderZone(folder.id, selectionDrag)}
            dropEdge={folderDropEdge(dnd?.indicator ?? null, folder.id)}
            dragging={dnd?.dragging?.kind === "folder" && dnd.dragging.id === folder.id}
            testIdPrefix={testIdPrefix}
          >
            {renderThreads(section.threads, folder.id)}
          </SessionListFolder>
        );
      })}
      <div
        {...rootZone}
        data-testid={`${testIdPrefix}-root`}
        className={cn(
          // `min-h-6` keeps an empty root droppable; it also replaces the flex item's content
          // minimum, so without `shrink-0` a long list squeezes the zone inside its scroll column
          // and its rows spill under the paging row that follows (#1724).
          "flex min-h-6 shrink-0 flex-col gap-1 rounded-md transition-colors",
          rootTarget && "bg-brand-tint ring-1 ring-brand ring-inset"
        )}
      >
        {renderThreads(sections.root, null)}
      </div>
      {empty && emptyMessage !== null ? (
        <Empty
          className="px-3 py-8"
          fill={false}
          icon={MessagesSquare}
          size="compact"
          title={emptyMessage}
        />
      ) : null}
    </>
  );
}

function sectionsWithoutExcluded(
  sections: Sections,
  excludedRowKeys: ReadonlySet<string> | null
): Sections {
  if (!excludedRowKeys || excludedRowKeys.size === 0) return sections;
  return {
    folders: sections.folders.map(section => ({
      ...section,
      threads: [...sessionListThreadsWithoutExcluded(section.threads, excludedRowKeys)],
    })),
    root: [...sessionListThreadsWithoutExcluded(sections.root, excludedRowKeys)],
  };
}

function PartitionStatus({
  page,
  retryTestId,
}: {
  page: SessionListPartitionPage | undefined;
  retryTestId: string;
}) {
  if (page?.loading) return <SessionGroupRowsSkeleton />;
  if (!page?.failed || page.sessions.length > 0) return null;
  return <GroupLoadFailure retryTestId={retryTestId} onRetry={page.retry} />;
}

/**
 * One container's threads (a folder, or the root). Its own boundary keeps the
 * container's drop target and per-row wiring stable across renders that leave
 * the container alone, so each memoized thread re-renders only for itself.
 */
function SectionThreads({
  threads,
  folderId,
  layout,
  dnd,
  selectionDrag,
  orderable,
  roots,
  placeholder,
  ownerOf,
  currentSessionId,
  collapsedThreads,
  subagentThreads,
  onThreadBranchChange,
  onSelectSession,
  selection,
  sessionActions,
  testIdPrefix,
}: Pick<
  SessionListSectionsProps,
  | "layout"
  | "dnd"
  | "selectionDrag"
  | "orderable"
  | "ownerOf"
  | "currentSessionId"
  | "collapsedThreads"
  | "subagentThreads"
  | "onThreadBranchChange"
  | "onSelectSession"
  | "selection"
  | "sessionActions"
  | "testIdPrefix"
> & {
  threads: readonly SessionThreadModel[];
  folderId: string | null;
  roots: SessionRootLookup;
  /** The rows stand in for a page that still loads, so they do not open. */
  placeholder: boolean;
}) {
  const locale = useLocale();

  const placedIds = threads.flatMap(thread =>
    sessionHasOwnPlacement(thread.session) ? [thread.session.id] : []
  );
  const containerOrderable = orderable && placedIds.length <= MAX_SESSION_LAYOUT_ORDER;
  // Only an order verb reads the served order, so a list sorted by activity keeps its wiring.
  const ids = useSharedValue(containerOrderable ? placedIds : NO_IDS);
  const container: SessionDropContainer = {
    folderId,
    orderable: containerOrderable,
    ids,
  };
  const rootIds = new Set(
    useSharedValue(threads.map(thread => sessionRowKeyFor(thread.session)).sort())
  );
  const wiring = useSessionThreadWiring({
    onSelectSession: session => {
      if (!placeholder) onSelectSession(session);
    },
    onThreadBranchChange,
    selection,
    sessionActions,
  });
  const { onAdopt } = wiring.sessionActions;
  // An empty selection carries nothing, and its object is rebuilt on each render.
  const rowSelectionDrag = selectionDrag?.selectedIds.size ? selectionDrag : undefined;
  // Only a thread's root row carries folder moves, order verbs, and its own drag source.
  const layoutFor = (session: SessionPayload): SessionThreadRootLayout => {
    const id = session.id;
    const rowComputerId = sessionComputerOf(session);
    const rowKey = sessionRowKeyFor(session, rowComputerId);
    if (!rootIds.has(rowKey)) {
      return {
        drag: dnd?.sessionRow(
          id,
          container,
          undefined,
          sessionRowNestTarget(roots, session, onAdopt, locale),
          true,
          rowComputerId
        ),
        dropEdge: rowDropEdge(dnd?.indicator ?? null, rowKey),
      };
    }
    const ownPlacement = sessionHasOwnPlacement(session);
    const reorder = (delta: -1 | 1) => {
      const next = shiftId(container.ids, id, delta);
      return next ? () => layout.reorderSessions(container.folderId, next) : undefined;
    };
    return {
      layoutMenu: ownPlacement
        ? {
            folders: layout.folders,
            folderId: container.folderId,
            onMove: folderId => layout.moveSession(id, folderId),
            ...(containerOrderable ? { onMoveUp: reorder(-1), onMoveDown: reorder(1) } : {}),
          }
        : undefined,
      drag: dnd?.sessionRow(
        id,
        container,
        rowSelectionDrag,
        sessionRowNestTarget(roots, session, onAdopt, locale),
        !ownPlacement,
        rowComputerId
      ),
      dropEdge: rowDropEdge(dnd?.indicator ?? null, rowKey),
      dragging: rowDragged(dnd?.dragging ?? null, rowKey),
    };
  };
  return (
    <SessionListThreadCatalog
      threads={threads}
      collapsedThreads={collapsedThreads}
      currentSessionId={currentSessionId}
      selectedIds={selection?.selectedIds}
    >
      {threads.map(thread => {
        const rowKey = sessionRowKeyFor(thread.session);
        return (
          <SessionListThread
            key={rowKey}
            session={thread.session}
            owner={ownerOf?.(thread.session)}
            ownerOf={ownerOf}
            childSessions={thread.childSessions}
            childrenInNeedsYou={thread.childrenInNeedsYou}
            currentSessionId={currentSessionId}
            collapsed={threadCollapsed(thread, collapsedThreads)}
            foldsByDefault={thread.foldsByDefault}
            revealed={threadRevealed(thread, collapsedThreads)}
            threadFolds={collapsedThreads}
            subagentThreads={subagentThreads}
            onThreadBranchChange={wiring.onThreadBranchChange}
            onSelectSession={wiring.onSelectSession}
            selection={wiring.selection}
            sessionActions={wiring.sessionActions}
            testIdPrefix={testIdPrefix}
            layoutFor={layoutFor}
          />
        );
      })}
    </SessionListThreadCatalog>
  );
}
