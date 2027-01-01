import { type Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import { useSessionTitleOf } from "./use-session-display-title";
import { sessionBatchAction } from "../lib/session-menu-actions";
import { use, useLayoutEffect, useRef, type KeyboardEvent } from "react";

import { SessionLabelPickerContext } from "../contexts/session-label-picker-context-value";
import { isEditableTarget } from "../lib/editable-target";
import { isSessionLabelOwner } from "../lib/session-labels-model";
import { sessionListShortcut, type SessionListShortcut } from "../lib/session-list-threads";
import type { SessionListShelf } from "../lib/session-list-shelf";
import type {
  SessionSelectionMoveUnder,
  SessionSelectionVerbs,
} from "../lib/session-selection-verbs";
import type { SessionPayload } from "../types";
import type { SessionLifecycleActionHandlers } from "./use-session-lifecycle-actions";
import {
  useSessionListBulkFolders,
  type SessionBulkFolderSource,
} from "./use-session-list-bulk-folders";
import { BATCH_SUBAGENT_SKIP } from "../lib/session-batch-eligibility";
import { copySessionText } from "../lib/session-copy";
import { sessionAdoptRefusal } from "../lib/session-reparent";
import { isSubagentSession } from "../lib/session-hierarchy";
import {
  distinctSessionTargets,
  sessionComputerOf,
  sessionOwnerKeyFor,
  sessionRowKey,
  sessionRowKeyFor,
} from "../lib/session-row-ref";
import { sessionSelectionCounts, useSessionSelection } from "./use-session-selection";
import { useSelector } from "@xstate/store-react";
import {
  isSubagentSelectionKey,
  subagentTarget,
  getSubagentParentArchivedSkip,
  withSubagentOrder,
  type SubagentSelectionEntry,
} from "../lib/subagent-selection";
import {
  subagentSelectionRegistryLogic,
  type SubagentSelectionRegistryStore,
} from "../stores/subagent-selection-registry-store";
import {
  withSubagentVerbs,
  type SubagentSelectionActions,
} from "./session-selection-subagent-verbs";

/** The rail's selectable subagent rows and the owner of their verbs. */
export interface SubagentSelectionSource {
  registry: SubagentSelectionRegistryStore;
  actions: SubagentSelectionActions;
}

/** Hosts without subagent rows read this empty registry, so the hook order never changes. */
const NO_SUBAGENT_ROWS = subagentSelectionRegistryLogic.createStore();

interface SessionListBulkSelectionInput {
  /** The list's identity: a new breadth, lens, or grouping is a new selection. */
  selectionKey: string;
  shelf: SessionListShelf;
  /** Every listed session; a grouped list joins what each expanded group reads. */
  sessions: readonly SessionPayload[];
  /** The ids of the rows the list shows or can reveal (children behind "Show N more"), in order; ranges and select-all follow it. */
  visibleOrder: readonly string[];
  sessionActions: SessionLifecycleActionHandlers;
  /** The list's folder layouts; absent while the list has no folders to move into. */
  folders: SessionBulkFolderSource;
  /**
   * Keeps selected sessions missing from `sessions` until their absence is confirmed. A
   * session moving between reads (a board card changing column) is briefly in neither.
   */
  holdMissing?: (missingIds: readonly string[]) => boolean;
  /** Present where delegated subagent rows join the selection (the rail). */
  subagents?: SubagentSelectionSource;
}

type ManyHandler = ((sessions: readonly SessionPayload[]) => void) | undefined;

/** Unselected listed sessions a selected one can move under; none outside a selection. */
function selectionMoveUnder(
  handler: SessionLifecycleActionHandlers["onMoveUnderMany"],
  sessions: readonly SessionPayload[],
  selected: readonly SessionPayload[],
  selectedIds: ReadonlySet<string>,
  titleOf: (session: SessionPayload) => string,
  locale: Locale
): SessionSelectionMoveUnder | undefined {
  if (
    !handler ||
    selected.length === 0 ||
    selected.some(session => sessionComputerOf(session) !== "local")
  )
    return undefined;
  const parents = sessions.filter(parent => {
    const parentKey = sessionRowKeyFor(parent);
    const parentComputer = sessionComputerOf(parent);
    return (
      !selectedIds.has(parentKey) &&
      selected.some(
        session =>
          sessionComputerOf(session) === parentComputer &&
          sessionAdoptRefusal(session, parent, locale) === null
      )
    );
  });
  if (parents.length === 0) return undefined;
  const movable = selected.filter(session =>
    parents.some(
      parent =>
        sessionComputerOf(session) === sessionComputerOf(parent) &&
        sessionAdoptRefusal(session, parent, locale) === null
    )
  ).length;
  return { parents, movable, onMoveUnder: parent => handler(selected, parent), titleOf };
}

/** Binds an optional bulk verb to the current selection; absent verbs stay absent. */
function bindToSelection(handler: ManyHandler, selected: readonly SessionPayload[]) {
  return handler ? () => handler(selected) : undefined;
}

/** Unarchive leaves out the subagent sessions that wait for their archived parent, by name. */
function bindUnarchive(
  handler: SessionLifecycleActionHandlers["onUnarchiveMany"],
  selected: readonly SessionPayload[],
  waiting: ReadonlySet<SessionPayload>,
  locale: Locale
) {
  if (!handler) return undefined;
  if (waiting.size === 0) return () => handler(selected);
  const skipped = new Map([[getSubagentParentArchivedSkip({}, { locale }), waiting.size]]);
  return () =>
    handler(
      selected.filter(session => !waiting.has(session)),
      skipped
    );
}

/** Later opens its dialog; its receipt names the subagent rows it leaves out, once it runs. */
function bindLater(
  handler: SessionLifecycleActionHandlers["onMoveToLaterMany"],
  selected: readonly SessionPayload[],
  subagents: number
) {
  if (!handler) return undefined;
  // A session-only selection opens Later exactly as before; only skipped subagents add a note.
  if (subagents === 0) return () => handler(selected);
  const skipped = new Map([[BATCH_SUBAGENT_SKIP, subagents]]);
  return () => handler(selected, skipped);
}

function resolveBulkDeleteHandler(input: {
  selectedSessions: readonly SessionPayload[];
  selectedSubagents: readonly SubagentSelectionEntry[];
  onDeleteMany: SessionLifecycleActionHandlers["onDeleteMany"];
  subagents: SubagentSelectionSource | undefined;
  keepFailed: (remainingIds: readonly string[]) => void;
}) {
  const { selectedSessions, selectedSubagents, onDeleteMany, subagents, keepFailed } = input;
  if (selectedSubagents.length === 0) {
    return onDeleteMany && (() => onDeleteMany(selectedSessions, keepFailed));
  }
  if (selectedSessions.length === 0) {
    return subagents && (() => subagents.actions.openDeleteMany(selectedSubagents, keepFailed));
  }
  return onDeleteMany && (() => onDeleteMany(selectedSessions, keepFailed, selectedSubagents));
}

function collectWaitingForArchivedParent(
  selectedSessions: readonly SessionPayload[],
  sessionsById: ReadonlyMap<string, SessionPayload>
) {
  return new Set(
    selectedSessions.filter(session => {
      const parentId = isSubagentSession(session) ? session.lineage?.parent_session_id : undefined;
      if (session.archived_at === null || !parentId) return false;
      const computerId = sessionComputerOf(session);
      const parent = sessionsById.get(sessionRowKey({ computerId, sessionId: parentId }));
      return parent !== undefined && parent.archived_at !== null;
    })
  );
}

function buildSessionSelectionVerbs(
  input: {
    sessions: readonly SessionPayload[];
    selectedSessions: readonly SessionPayload[];
    selectedSubagents: readonly SubagentSelectionEntry[];
    selectedIdSet: ReadonlySet<string>;
    waitingForParent: ReadonlySet<SessionPayload>;
    counts: ReturnType<typeof sessionSelectionCounts>;
    actionPending: boolean;
    deleteSelected: (() => void) | undefined;
    sessionActions: SessionLifecycleActionHandlers;
    subagents: SubagentSelectionSource | undefined;
    openLabelPicker: React.ContextType<typeof SessionLabelPickerContext>;
    folderMenu: ReturnType<typeof useSessionListBulkFolders> extends infer T
      ? T extends { menu: infer M }
        ? M
        : undefined
      : undefined;
    titleOf: (session: SessionPayload) => string;
  },
  locale: Locale
): SessionSelectionVerbs {
  const {
    sessions,
    selectedSessions,
    selectedSubagents,
    selectedIdSet,
    waitingForParent,
    counts,
    actionPending,
    deleteSelected,
    sessionActions,
    subagents,
    openLabelPicker,
    folderMenu,
    titleOf,
  } = input;
  const eligibleLabelRoots = selectedSessions.filter(isSessionLabelOwner);
  const skippedLabelCount =
    selectedSessions.length - eligibleLabelRoots.length + selectedSubagents.length;
  const firstLabelRoot = eligibleLabelRoots[0];
  return {
    // Held sessions have no payload to act on, so the count names what the verbs receive.
    count: selectedSessions.length,
    markSeenable: selectedSessions.filter(
      sessionBatchAction("mark-seen", undefined, locale).eligible
    ).length,
    topLevelable: selectedSessions.filter(
      sessionBatchAction("make-top-level", undefined, locale).eligible
    ).length,
    stoppable: counts.stoppable,
    archivable: counts.archivable,
    archivableLive: counts.archivableLive,
    unarchivable: counts.unarchivable - waitingForParent.size,
    laterable: counts.laterable,
    backFromLaterable: counts.backFromLaterable,
    labelable: openLabelPicker ? eligibleLabelRoots.length : 0,
    disabled: actionPending,
    onLabels:
      openLabelPicker && firstLabelRoot
        ? () =>
            openLabelPicker({
              targets: eligibleLabelRoots,
              skippedCount: skippedLabelCount,
              computerId: sessionComputerOf(firstLabelRoot),
              profileName: firstLabelRoot.profile_name,
            })
        : undefined,
    onDelete: deleteSelected,
    onStop: bindToSelection(sessionActions.onStopMany, selectedSessions),
    onArchive: bindToSelection(sessionActions.onArchiveMany, selectedSessions),
    onUnarchive: bindUnarchive(
      sessionActions.onUnarchiveMany,
      selectedSessions,
      waitingForParent,
      locale
    ),
    onMoveToLater: bindLater(
      sessionActions.onMoveToLaterMany,
      selectedSessions,
      subagents ? selectedSubagents.length : 0
    ),
    onBackFromLater: bindToSelection(sessionActions.onBackFromLaterMany, selectedSessions),
    onMarkSeen: bindToSelection(sessionActions.onMarkSeenMany, selectedSessions),
    onMakeTopLevel: bindToSelection(sessionActions.onMakeTopLevelMany, selectedSessions),
    onCopyTitles: () => void copySessionText(selectedSessions.map(titleOf).join("\n"), "Titles"),
    onCopyIds: () =>
      void copySessionText(selectedSessions.map(session => session.id).join("\n"), "Session IDs"),
    branches: selectedSessions.filter(session => session.branch).length,
    onCopyBranches: () =>
      void copySessionText(
        selectedSessions.flatMap(session => (session.branch ? [session.branch] : [])).join("\n"),
        "Branch names"
      ),
    moveUnder: selectionMoveUnder(
      sessionActions.onMoveUnderMany,
      sessions,
      selectedSessions,
      selectedIdSet,
      titleOf,
      locale
    ),
    folders: folderMenu,
  };
}

/**
 * The list's bulk selection: the visible row order, the per-row selection
 * contract, the selection bar's counts and verbs, folder moves by menu and
 * drag, and the list keyboard shortcuts. A grouped list keeps one selection
 * across its groups: lifecycle verbs route each session to its owner, and a
 * folder move needs the selection inside one group's pair.
 */
export function useSessionListBulkSelection({
  selectionKey,
  shelf,
  sessions,
  visibleOrder: sessionOrder,
  sessionActions,
  folders,
  holdMissing,
  subagents,
}: SessionListBulkSelectionInput) {
  const locale = useLocale();

  const titleOf = useSessionTitleOf();
  const openLabelPicker = use(SessionLabelPickerContext);
  const rail = useSelector(subagents?.registry ?? NO_SUBAGENT_ROWS, snapshot => snapshot.context);
  // Each open subagent branch follows its parent row, so ranges and Select all reach it.
  const visibleOrder = withSubagentOrder(sessionOrder, rail.branches);
  const selection = useSessionSelection(
    selectionKey,
    shelf,
    sessions,
    holdMissing,
    subagents ? key => key in rail.entries : undefined
  );
  // Ranges read the order on screen when the operator clicks. Holding it outside
  // the row contract keeps a fold, which reorders nothing a row shows, from
  // handing every row a new selection object.
  const visibleOrderRef = useRef(visibleOrder);
  useLayoutEffect(() => {
    visibleOrderRef.current = visibleOrder;
  }, [visibleOrder]);
  const sessionsById = new Map(sessions.map(session => [sessionRowKeyFor(session), session]));
  const selectedRows = selection.selectedIds.flatMap(id => {
    const session = sessionsById.get(id);
    return session ? [session] : [];
  });
  const selectedSessions = distinctSessionTargets(selectedRows);
  const subagentTargets = new Map<string, SubagentSelectionEntry>();
  const selectedTargetKeys = new Map<string, string>();
  for (const id of selection.selectedIds) {
    if (!isSubagentSelectionKey(id)) continue;
    const entry = rail.entries[id];
    if (!entry) continue;
    const target = subagentTarget(entry);
    subagentTargets.set(target.key, target);
    selectedTargetKeys.set(id, target.key);
  }
  const selectedSubagents = [...subagentTargets.values()];
  const selectedIdSet = new Set(selection.selectedIds);
  // A selection can hold a row that still works, so its verbs wait for the rows too.
  const lifecyclePending =
    sessionActions.pendingAction !== null || sessionActions.pendingSessionIds.length > 0;
  const folderMove = useSessionListBulkFolders({
    source: folders,
    sessions,
    selectedIds: selectedIdSet,
    visibleOrder,
    shelf,
    busy: lifecyclePending,
    onMoved: selection.clear,
  });
  const actionPending = lifecyclePending || (folderMove?.pending ?? false);
  const keepFailed = (remainingIds: readonly string[]) => {
    const failed = new Set(remainingIds);
    selection.prune(
      selection.selectedIds.filter(key => {
        const row = sessionsById.get(key);
        return failed.has(row ? sessionOwnerKeyFor(row) : (selectedTargetKeys.get(key) ?? key));
      })
    );
    if (remainingIds.length === 0) selection.clear();
  };
  // Subagents delete through their own route, never as sessions: a selection of subagents alone
  // confirms in the subagent dialog, and a mixed one counts them in the sessions' confirmation.
  const deleteSelected = resolveBulkDeleteHandler({
    selectedSessions,
    selectedSubagents,
    onDeleteMany: sessionActions.onDeleteMany,
    subagents,
    keepFailed,
  });
  const shortcuts: Record<SessionListShortcut, () => void> = {
    clear: selection.clear,
    "select-all": () => selection.selectAll(visibleOrder),
    delete: () => deleteSelected?.(),
  };

  const onKeyDown = (event: KeyboardEvent<HTMLElement>) => {
    if (event.defaultPrevented || isEditableTarget(event.target)) return;
    if (!event.currentTarget.contains(event.target as Node)) return;
    const shortcut = sessionListShortcut(event, selection.mode, actionPending);
    if (shortcut === null) return;
    event.preventDefault();
    event.stopPropagation();
    shortcuts[shortcut]();
  };

  const visible = new Set(visibleOrder);
  const counts = sessionSelectionCounts(
    selectedSessions,
    selectedRows.flatMap(row =>
      visible.has(sessionRowKeyFor(row)) ? [sessionOwnerKeyFor(row)] : []
    )
  );
  // An archived subagent session under an archived listed parent cannot unarchive first.
  const targets = distinctSessionTargets(sessions);
  const waitingForParent = collectWaitingForArchivedParent(
    selectedSessions,
    new Map(targets.map(session => [sessionOwnerKeyFor(session), session]))
  );
  const sessionVerbs = buildSessionSelectionVerbs(
    {
      sessions: targets,
      selectedSessions,
      selectedSubagents,
      selectedIdSet: new Set(selectedSessions.map(session => sessionOwnerKeyFor(session))),
      waitingForParent,
      counts,
      actionPending,
      deleteSelected,
      sessionActions,
      subagents,
      openLabelPicker,
      folderMenu: folderMove?.menu,
      titleOf,
    },
    locale
  );
  const { onStopMany, onArchiveMany } = sessionActions;
  const verbs = withSubagentVerbs(
    sessionVerbs,
    selectedSessions,
    selectedSubagents,
    subagents?.actions,
    titleOf,
    {
      stop: onStopMany && (onSettled => onStopMany(selectedSessions, onSettled)),
      archive: onArchiveMany && (onSettled => onArchiveMany(selectedSessions, onSettled)),
      unarchiveWaiting: waitingForParent.size,
    },
    locale
  );

  return {
    /** The selection bar replaces the toolbar while rows are selected. */
    active: selection.mode,
    /** The selection store, for hosts whose items subscribe to their own membership. */
    store: selection.store,
    rowSelection: {
      ...selection,
      selectedIds: selectedIdSet,
      toggleRange: (id: string) => selection.toggleRange(id, visibleOrderRef.current),
      verbs,
      ...(subagents ? { subagentRegistry: subagents.registry } : {}),
    },
    bar: {
      verbs,
      hiddenByFilter: counts.hiddenByFilter,
      allSelected: visibleOrder.length > 0 && visibleOrder.every(id => selectedIdSet.has(id)),
      onSelectAll: shortcuts["select-all"],
      onClear: selection.clear,
    },
    /** What dragging a selected row carries; absent without folders. */
    drag: folderMove?.drag,
    folderMove,
    onKeyDown,
  };
}
