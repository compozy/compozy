import * as m from "@compozy/i18n/messages/session_sidebar";
import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import { Pin } from "@compozy/ui/icons";
import { useId } from "react";

import { Empty, Icon } from "@compozy/ui";

import { isRemoteComputerId } from "@/lib/computer-scope";
import { emptyForScope } from "@/systems/profiles";

import type { MultiComputerPinnedRead } from "../../hooks/use-multi-computer-pinned";
import { usePinnedSessionLocations } from "../../hooks/use-pinned-session-locations";
import type { SessionListViewModel } from "../../hooks/use-session-list-view";
import {
  rowDragged,
  rowDropEdge,
  useSessionListDnd,
  type SessionDropLayout,
} from "../../hooks/use-session-list-dnd";
import { changedSlotSlice, shiftId } from "../../lib/session-folders";
import {
  SessionListComputerContext,
  sessionComputerReadable,
} from "../../lib/session-list-computer";
import {
  buildSessionListThreads,
  threadCollapsed,
  threadRevealed,
} from "../../lib/session-list-threads";
import {
  SESSION_LIST_PINNED_FOLD_KEY,
  SessionListPinnedSectionContext,
  sessionListPinnedCount,
} from "../../lib/session-list-pinned";
import { SessionListBadgeContext } from "../../lib/session-list-row-badge";
import { SessionListLocationContext } from "../../lib/session-row-location";
import { sessionComputerOf, sessionRowKey } from "../../lib/session-row-ref";
import type { SessionThreadFoldSet, SessionSubagentFolds } from "../../lib/session-sidebar-scope";
import type { SessionThreadBranchChange } from "../../lib/session-thread-branch";
import type { SessionListTarget, SessionPayload } from "../../types";
import type { SessionLifecycleActionHandlers } from "../../hooks/use-session-lifecycle-actions";
import { SessionListCatalogNavigation } from "./session-list-controls";
import { GroupLoadFailure } from "./session-list-group-note";
import { SessionListGroupToggle } from "./session-list-group-toggle";
import { SessionListThreadCatalog } from "./session-list-thread-catalog";
import { SessionListThread, type SessionThreadRootLayout } from "./session-list-thread";

import type { SessionRowSelection } from "../../hooks/use-session-selection";
export interface SessionListPinnedProps {
  selection?: SessionRowSelection;
  view: SessionListViewModel;
  /** Optional combined multi-computer Pinned read (`Q8`, `R10`). */
  pinnedOverride?: MultiComputerPinnedRead;
  filtering: boolean;
  collapsedThreads: SessionThreadFoldSet;
  subagentThreads: SessionSubagentFolds;
  currentSessionId?: string;
  onThreadBranchChange: SessionThreadBranchChange;
  onSelectSession: (session: SessionListTarget) => void;
  sessionActions: SessionLifecycleActionHandlers;
  testIdPrefix: string;
  /**
   * The Pinned shelf (#2136): the pins alone, without the section's fold header, and an empty
   * state that says how to pin when there is none.
   */
  shelf?: boolean;
}

/**
 * The Pinned section above every group, folder and row of the active list: the sessions the
 * operator pinned, in the operator's order (a new pin on top), each carrying its subtree nested
 * under it. Its group and folder keep their place for the unpin, which returns the whole subtree.
 * Pins reorder by drag or by Move up and Move down where the list reads one pair; they carry no
 * folder verbs. No pins, or a search that matches none, shows no section.
 */
export function SessionListPinned(props: SessionListPinnedProps) {
  const { view, pinnedOverride, filtering, testIdPrefix, shelf = false } = props;
  const locale = useLocale();
  const headerId = useId();
  const pinned: MultiComputerPinnedRead | undefined = pinnedOverride ?? view.pinned;
  if (!pinned || pinned.loading) return null;
  const testId = `${testIdPrefix}-pinned`;
  if (shelf) return <SessionListPinnedShelf {...props} pinned={pinned} testId={testId} />;
  // A failed refresh keeps the pins it already shows; the paging row below offers Retry.
  if (pinned.failed && pinned.sessions.length === 0) {
    return <GroupLoadFailure retryTestId={`${testId}-retry`} onRetry={pinned.retry} />;
  }
  // A page emptied by an unpin keeps the section while other pages hold pins, so Previous stays.
  if (pinned.sessions.length === 0 && !pinned.more) return null;
  const collapsed = view.collapsedGroupKeys.has(SESSION_LIST_PINNED_FOLD_KEY);
  return (
    <section
      role="group"
      aria-labelledby={headerId}
      className="shrink-0 pb-2 data-collapsed:pb-0"
      data-collapsed={collapsed ? "true" : undefined}
      data-testid={testId}
    >
      <div className="sticky top-0 z-10 grid min-w-0 grid-cols-[minmax(0,1fr)_1.5rem] items-center gap-1 bg-sunken py-1 pe-1">
        <SessionListGroupToggle
          collapsed={collapsed}
          count={sessionListPinnedCount(pinned, filtering, locale)}
          sectionIcon={<Icon as={Pin} size="lg" className="text-subtle" aria-hidden="true" />}
          identity={
            <span id={headerId} className="min-w-0 truncate text-item-title font-semibold text-fg">
              {m.session_sidebar_pinned_heading({}, { locale })}
            </span>
          }
          onToggle={() => view.toggleGroup(SESSION_LIST_PINNED_FOLD_KEY)}
          testId={`${testId}-toggle`}
        />
      </div>
      {collapsed ? null : <SessionListPinnedRows {...props} pinned={pinned} />}
    </section>
  );
}

/**
 * The Pinned shelf's body: the pins in their order with what they carry, their location lines and
 * reorder verbs, or what to do when nothing is pinned. A failed first read offers Retry.
 */
function SessionListPinnedShelf(
  props: SessionListPinnedProps & { pinned: MultiComputerPinnedRead; testId: string }
) {
  const locale = useLocale();

  const { pinned, testId, filtering, view } = props;
  if (pinned.failed && pinned.sessions.length === 0) {
    return <GroupLoadFailure retryTestId={`${testId}-retry`} onRetry={pinned.retry} />;
  }
  if (pinned.sessions.length === 0 && !pinned.more) {
    return (
      <Empty
        className="px-3 py-8"
        data-testid={`${testId}-empty`}
        description={
          filtering
            ? undefined
            : m.session_sidebar_choose_pin_to_top_on_a_session_to({}, { locale })
        }
        fill={false}
        icon={Pin}
        size="compact"
        title={`${emptyForScope(filtering ? m.session_sidebar_matching_pinned_sessions({}, { locale }) : m.session_sidebar_pinned_sessions({}, { locale }), view.scopeLabel, locale)}.`}
      />
    );
  }
  return (
    <div data-testid={testId}>
      <SessionListPinnedRows {...props} />
    </div>
  );
}

/**
 * A section's threads: nested by the list's hierarchy, or one row per session, whatever parent it
 * keeps, where each row stands alone.
 */
function pinnedSectionThreads(
  sessions: readonly SessionPayload[],
  flat: boolean | undefined,
  locale: Locale
) {
  if (!flat) return buildSessionListThreads(sessions, "", undefined, locale);
  return sessions.flatMap(session => buildSessionListThreads([session], "", undefined, locale));
}

export function SessionListPinnedRows({
  view,
  pinned,
  collapsedThreads,
  selection,
  subagentThreads,
  currentSessionId,
  onThreadBranchChange,
  onSelectSession,
  sessionActions,
  testIdPrefix,
  filtering,
  pinnedSection = true,
  flat,
}: SessionListPinnedProps & {
  pinned: MultiComputerPinnedRead;
  /** False where the rows are not pins (the Always-on shelf): a pinned row keeps its pin mark. */
  pinnedSection?: boolean;
  /** Every row stands alone (the Always-on shelf): a main nested under another stays its own agent. */
  flat?: boolean;
}) {
  const locale = useLocale();

  const threads = pinnedSectionThreads(pinned.sessions, flat, locale);
  const ownerOf = view.aggregate ? view.ownerOf : undefined;
  const paged = pinned.more || pinned.failed;
  // A search can list a carried row as a root, so pins reorder only over the unfiltered section.
  const pinIds = threads.flatMap(thread => (thread.session.pinned_at ? [thread.session.id] : []));
  const reorder =
    !filtering && pinned.reorder
      ? (nextIds: readonly string[]) => {
          const changed = changedSlotSlice(pinIds, nextIds);
          if (changed.length > 0) pinned.reorder?.(changed);
        }
      : undefined;
  const dnd = useSessionListDnd(reorder ? pinnedDropLayout(reorder) : undefined, {
    manual: true,
    reorderable: reorder !== undefined,
    computerId: view.computerId,
  });
  const layoutFor = sessionListPinnedLayout(pinIds, reorder, dnd);
  const badgeOf = pinned.badgeOf ?? view.badgeOf;
  // An offline or read-only computer's pins keep their cached location, with no new reads.
  const locationOf = usePinnedSessionLocations(pinned.sessions, badgeOf, session =>
    sessionComputerReadable(pinned.computerBySessionId, session)
  );
  const listContent = (
    <SessionListLocationContext value={locationOf}>
      <SessionListBadgeContext value={badgeOf}>
        <div className="flex flex-col gap-1">
          <SessionListThreadCatalog
            threads={threads}
            collapsedThreads={collapsedThreads}
            currentSessionId={currentSessionId}
          >
            {threads.map(thread => {
              const computerId = sessionComputerOf(thread.session);
              const rowKey = sessionRowKey({ computerId, sessionId: thread.session.id });
              return (
                <SessionListThread
                  selection={selection}
                  key={rowKey}
                  session={thread.session}
                  childSessions={thread.childSessions}
                  currentSessionId={currentSessionId}
                  owner={ownerOf?.(thread.session)}
                  ownerOf={ownerOf}
                  collapsed={threadCollapsed(thread, collapsedThreads)}
                  foldsByDefault={thread.foldsByDefault}
                  revealed={threadRevealed(thread, collapsedThreads)}
                  threadFolds={collapsedThreads}
                  subagentThreads={subagentThreads}
                  onThreadBranchChange={onThreadBranchChange}
                  onSelectSession={session => {
                    const targetComputer = sessionComputerOf(session, computerId);
                    onSelectSession(
                      isRemoteComputerId(targetComputer)
                        ? { ...session, computerId: targetComputer }
                        : session
                    );
                  }}
                  sessionActions={sessionActions}
                  testIdPrefix={testIdPrefix}
                  layoutFor={layoutFor}
                />
              );
            })}
          </SessionListThreadCatalog>
        </div>
      </SessionListBadgeContext>
    </SessionListLocationContext>
  );
  return (
    <SessionListPinnedSectionContext value={pinnedSection}>
      {pinned.computerBySessionId ? (
        <SessionListComputerContext value={pinned.computerBySessionId}>
          {listContent}
        </SessionListComputerContext>
      ) : (
        listContent
      )}
      {pinned.catalog && paged ? <SessionListCatalogNavigation catalog={pinned.catalog} /> : null}
    </SessionListPinnedSectionContext>
  );
}

/** The Pinned section's drop verbs: a row dropped between pins reorders them, nothing else. */
function pinnedDropLayout(reorder: (sessionIds: readonly string[]) => void): SessionDropLayout {
  return {
    folders: [],
    moveSession: () => undefined,
    reorderFolders: () => undefined,
    reorderSessions: (_folderId, sessionIds) => reorder(sessionIds),
  };
}

/**
 * Each pin's drag source, drop edge and Move up and Move down; the rows a pin carries keep their
 * order under it and take no order verbs. Absent while the section cannot reorder.
 */
function sessionListPinnedLayout(
  ids: readonly string[],
  reorder: ((sessionIds: readonly string[]) => void) | undefined,
  dnd: ReturnType<typeof useSessionListDnd>
): ((session: SessionPayload) => SessionThreadRootLayout | undefined) | undefined {
  if (!reorder) return undefined;
  // A carried row whose pin is outside this read stands as a root here; only pins reorder.
  const container = { folderId: null, ids };
  const pins = new Set(ids);
  return session => {
    if (!pins.has(session.id)) return undefined;
    const move = (delta: -1 | 1) => {
      const next = shiftId(ids, session.id, delta);
      return next ? () => reorder(next) : undefined;
    };
    const rowComputerId = sessionComputerOf(session);
    const rowKey = sessionRowKey({ computerId: rowComputerId, sessionId: session.id });
    return {
      // A pin files nowhere from Pinned: its folder verbs stay with its place in the list.
      layoutMenu: {
        folders: [],
        folderId: null,
        onMove: () => undefined,
        onMoveUp: move(-1),
        onMoveDown: move(1),
      },
      drag: dnd.sessionRow(session.id, container, undefined, undefined, false, rowComputerId),
      dropEdge: rowDropEdge(dnd.indicator, rowKey),
      dragging: rowDragged(dnd.dragging, rowKey),
    };
  };
}
