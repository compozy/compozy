import { useLocale } from "@compozy/i18n/react";
import type { SessionThreadBranchChange } from "../../lib/session-thread-branch";
import { MessagesSquare } from "@compozy/ui/icons";
import { use } from "react";

import { Empty } from "@compozy/ui";

import { SessionListExcludedRowKeysContext } from "../../contexts/session-list-excluded-row-keys-context";

import type { SessionLifecycleActionHandlers } from "../../hooks/use-session-lifecycle-actions";
import type { SessionRowSelection } from "../../hooks/use-session-selection";
import {
  threadCollapsed,
  threadRevealed,
  type SessionThreadModel,
} from "../../lib/session-list-threads";
import type { SessionListTarget, SessionPayload } from "../../types";
import type { ProfileOwner, ProfileOwnerLabel } from "@/systems/profiles";
import {
  useSessionListDnd,
  sessionRowNestTarget,
  rowDropEdge,
  rowDragged,
} from "../../hooks/use-session-list-dnd";
import {
  useSessionRootLookup,
  useSessionThreadWiring,
} from "../../hooks/use-session-list-row-wiring";
import { SessionListRowOccurrenceContext } from "../../contexts/session-list-row-occurrence-context-value";
import { sessionHasOwnPlacement } from "../../lib/session-folders";
import { sessionListSelectedOwnerKeys } from "../../lib/session-list-label-occurrence";
import { sessionListThreadsWithoutExcluded } from "../../lib/session-list-needs-you";
import { sessionComputerOf, sessionRowKeyFor } from "../../lib/session-row-ref";
import { SessionListThreadCatalog } from "./session-list-thread-catalog";
import { SessionListThread } from "./session-list-thread";
import type { SessionThreadFoldSet, SessionSubagentFolds } from "../../lib/session-sidebar-scope";

export interface SessionListThreadListProps {
  threads: readonly SessionThreadModel[];
  collapsedThreads: SessionThreadFoldSet;
  subagentThreads: SessionSubagentFolds;
  currentSessionId?: string;
  /** Resolves each row's owner. Absent in a scoped list. */
  ownerOf?: (session: ProfileOwnerLabel) => ProfileOwner;
  onThreadBranchChange: SessionThreadBranchChange;
  onSelectSession: (session: SessionListTarget) => void;
  /** Bulk selection; absent where the list is read-only (grouped lists). */
  selection?: SessionRowSelection;
  /** Rows whose computer has no bound lifecycle or folder mutations. */
  readOnly?: boolean;
  sessionActions: SessionLifecycleActionHandlers;
  testIdPrefix: string;
  /** Shown in place of the threads when none survive the filter; `null` shows nothing. */
  emptyMessage: string | null;
}

/** The single-workspace breadth: provenance threads in served order, or the empty state. */
export function SessionListThreadList({
  threads,
  collapsedThreads,
  subagentThreads,
  currentSessionId,
  ownerOf,
  onThreadBranchChange,
  onSelectSession,
  selection,
  readOnly = false,
  sessionActions,
  testIdPrefix,
  emptyMessage,
}: SessionListThreadListProps) {
  const locale = useLocale();

  const excludedRowKeys = use(SessionListExcludedRowKeysContext);
  const visibleThreads = sessionListThreadsWithoutExcluded(threads, excludedRowKeys);
  const dnd = useSessionListDnd(undefined, { manual: false, reorderable: false });
  const roots = useSessionRootLookup(
    new Map(visibleThreads.map(thread => [sessionRowKeyFor(thread.session), thread.session]))
  );
  const wiring = useSessionThreadWiring({
    onSelectSession,
    onThreadBranchChange,
    selection,
    sessionActions,
  });
  const { onAdopt } = wiring.sessionActions;
  // Branches keep a selected child visible. A Multiple label section counts only its own copies.
  const occurrenceKey = use(SessionListRowOccurrenceContext);
  const selectedIds = sessionListSelectedOwnerKeys(
    selection?.selectedIds,
    occurrenceKey === null
      ? []
      : visibleThreads.flatMap(thread => [thread.session, ...thread.childSessions]),
    occurrenceKey
  );
  const rowLayout = (session: SessionPayload) => {
    const rowComputerId = sessionComputerOf(session);
    const rowKey = sessionRowKeyFor(session, rowComputerId);
    return {
      drag: dnd.sessionRow(
        session.id,
        { folderId: null, ids: [] },
        undefined,
        sessionRowNestTarget(roots, session, onAdopt, locale),
        !sessionHasOwnPlacement(session),
        rowComputerId
      ),
      dropEdge: rowDropEdge(dnd.indicator, rowKey),
      dragging: rowDragged(dnd.dragging, rowKey),
    };
  };
  return (
    <SessionListThreadCatalog
      threads={visibleThreads}
      collapsedThreads={collapsedThreads}
      currentSessionId={currentSessionId}
      selectedIds={selectedIds}
    >
      {visibleThreads.map(thread => {
        const rowKey = sessionRowKeyFor(thread.session);
        return (
          <SessionListThread
            key={rowKey}
            session={thread.session}
            layoutFor={readOnly ? undefined : rowLayout}
            showActions={!readOnly}
            childSessions={thread.childSessions}
            childrenInNeedsYou={thread.childrenInNeedsYou}
            currentSessionId={currentSessionId}
            owner={ownerOf?.(thread.session)}
            ownerOf={ownerOf}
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
          />
        );
      })}
      {threads.length === 0 && emptyMessage !== null ? (
        <Empty
          className="px-3 py-8"
          fill={false}
          icon={MessagesSquare}
          size="compact"
          title={emptyMessage}
        />
      ) : null}
    </SessionListThreadCatalog>
  );
}
