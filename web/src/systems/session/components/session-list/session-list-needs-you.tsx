import { ChevronRight, Pin } from "@compozy/ui/icons";

import { Icon, StateGlyph, cn } from "@compozy/ui";

import { isRemoteComputerId } from "@/lib/computer-scope";

import { SessionListExcludedRowKeysContext } from "../../contexts/session-list-excluded-row-keys-context";
import type { MultiComputerPinnedRead } from "../../hooks/use-multi-computer-pinned";
import { usePinnedSessionLocations } from "../../hooks/use-pinned-session-locations";
import type { SessionLifecycleActionHandlers } from "../../hooks/use-session-lifecycle-actions";
import type { SessionListNeedsYouRead } from "../../hooks/use-session-list-needs-you-read";
import type { SessionListViewModel } from "../../hooks/use-session-list-view";
import {
  SessionListComputerContext,
  sessionComputerReadable,
} from "../../lib/session-list-computer";
import {
  resolveEffectiveTopTab,
  sessionListNeedsYouCount,
  sessionListShowNeedsYouTab,
  type SessionListTopTab,
} from "../../lib/session-list-needs-you";
import {
  SESSION_LIST_PINNED_FOLD_KEY,
  sessionListPinnedCount,
} from "../../lib/session-list-pinned";
import { SessionListBadgeContext } from "../../lib/session-list-row-badge";
import { SessionListLocationContext } from "../../lib/session-row-location";
import {
  buildSessionListThreads,
  threadCollapsed,
  threadRevealed,
} from "../../lib/session-list-threads";
import { sessionComputerOf, sessionRowKey } from "../../lib/session-row-ref";
import type { SessionSubagentFolds, SessionThreadFoldSet } from "../../lib/session-sidebar-scope";
import type { SessionThreadBranchChange } from "../../lib/session-thread-branch";
import type { SessionListTarget } from "../../types";
import { SessionListCatalogNavigation } from "./session-list-controls";
import { GroupLoadFailure } from "./session-list-group-note";
import {
  SessionListPinned,
  SessionListPinnedRows,
  type SessionListPinnedProps,
} from "./session-list-pinned";
import { SessionListThread } from "./session-list-thread";
import { SessionListThreadCatalog } from "./session-list-thread-catalog";

export interface SessionListPriorityTabsProps extends SessionListPinnedProps {
  needsYou?: SessionListNeedsYouRead;
  activeTab: SessionListTopTab;
  onSelectTab: (tab: SessionListTopTab) => void;
}

/**
 * Mutually exclusive `Needs you` | `Pinned` top tabbed section (`_uiux.md` S1, `US-003` AC-3.2):
 * - When `Needs you` has no rows (or is suppressed under `Sort by: Attention first`, or on the
 *   dedicated `Pinned` shelf), delegates directly to `SessionListPinned` so existing Pinned header
 *   geometry and focus semantics stay unchanged.
 * - When `Needs you` has rows, renders a side-by-side mutually exclusive tab bar (`Needs you` |
 *   `Pinned`) with tabular counts and a trailing collapse chevron, fitting cleanly at `240px`.
 */
export function SessionListPriorityTabs(props: SessionListPriorityTabsProps) {
  const {
    view,
    pinnedOverride,
    needsYou,
    activeTab,
    onSelectTab,
    filtering,
    testIdPrefix,
    shelf = false,
  } = props;
  const pinned: MultiComputerPinnedRead | undefined = pinnedOverride ?? view.pinned;
  const showNeedsYou = !shelf && sessionListShowNeedsYouTab(view.shelf, view.sort);
  const hasNeedsYou =
    showNeedsYou &&
    Boolean(
      needsYou &&
      !needsYou.loading &&
      (needsYou.sessions.length > 0 || needsYou.more || needsYou.failed)
    );
  const hasPinned = Boolean(
    pinned && !pinned.loading && (pinned.sessions.length > 0 || pinned.more || pinned.failed)
  );

  // Dedicated Pinned shelf or Pinned-only state (including `Sort by: Attention first`):
  if (shelf || !hasNeedsYou) {
    return <SessionListPinned {...props} />;
  }

  const effectiveTab = resolveEffectiveTopTab(activeTab, hasNeedsYou, hasPinned);
  if (!effectiveTab) return null;

  const collapsed = view.collapsedGroupKeys.has(SESSION_LIST_PINNED_FOLD_KEY);
  const needsYouCount = needsYou ? sessionListNeedsYouCount(needsYou, filtering) : null;
  const pinnedCount = pinned ? sessionListPinnedCount(pinned, filtering) : null;

  return (
    <SessionListExcludedRowKeysContext value={null}>
      <section
        aria-label={effectiveTab === "needs_you" ? "Needs you" : "Pinned"}
        className={cn(
          "flex shrink-0 flex-col gap-0.5",
          collapsed ? "pb-1" : "mb-1 border-b border-line pb-2"
        )}
        data-active-tab={effectiveTab}
        data-collapsed={collapsed ? "true" : undefined}
        data-testid={`${testIdPrefix}-priority-tabs`}
      >
        <div className="sticky top-0 z-10 flex min-w-0 items-center gap-1 bg-sunken py-1">
          <div
            aria-label="Priority views"
            className="flex min-w-0 flex-1 items-center gap-0.5 rounded-md bg-surface-1/60 p-0.5"
            role="tablist"
          >
            <button
              aria-selected={effectiveTab === "needs_you"}
              className={cn(
                "flex min-h-6.5 min-w-0 flex-auto cursor-pointer items-center justify-center gap-1 rounded-sm px-1.5 text-eyebrow font-medium whitespace-nowrap transition-colors outline-none focus-visible:shadow-focus-ring",
                effectiveTab === "needs_you"
                  ? "bg-surface-2 text-fg"
                  : "text-subtle hover:bg-surface-2/50 hover:text-fg-2"
              )}
              data-testid={`${testIdPrefix}-tab-needs-you`}
              onClick={() => {
                onSelectTab("needs_you");
                if (collapsed) view.toggleGroup(SESSION_LIST_PINNED_FOLD_KEY);
              }}
              role="tab"
              type="button"
            >
              <StateGlyph size="sm" state="attention" still />
              <span className="truncate">Needs you</span>
              {needsYouCount !== null ? (
                <span className="shrink-0 text-micro text-subtle tabular-nums">
                  {needsYouCount}
                </span>
              ) : null}
            </button>

            {hasPinned ? (
              <button
                aria-selected={effectiveTab === "pinned"}
                className={cn(
                  "flex min-h-6.5 min-w-0 flex-auto cursor-pointer items-center justify-center gap-1 rounded-sm px-1.5 text-eyebrow font-medium whitespace-nowrap transition-colors outline-none focus-visible:shadow-focus-ring",
                  effectiveTab === "pinned"
                    ? "bg-surface-2 text-fg"
                    : "text-subtle hover:bg-surface-2/50 hover:text-fg-2"
                )}
                data-testid={`${testIdPrefix}-tab-pinned`}
                onClick={() => {
                  onSelectTab("pinned");
                  if (collapsed) view.toggleGroup(SESSION_LIST_PINNED_FOLD_KEY);
                }}
                role="tab"
                type="button"
              >
                <Icon aria-hidden="true" as={Pin} className="shrink-0 text-subtle" size="sm" />
                <span className="truncate">Pinned</span>
                {pinnedCount !== null ? (
                  <span className="shrink-0 text-micro text-subtle tabular-nums">
                    {pinnedCount}
                  </span>
                ) : null}
              </button>
            ) : null}
          </div>

          <button
            aria-expanded={!collapsed}
            aria-label={collapsed ? "Expand priority section" : "Collapse priority section"}
            className="grid size-6 shrink-0 cursor-pointer place-items-center rounded-sm text-subtle transition-colors hover:bg-surface-2 hover:text-fg focus-visible:shadow-focus-ring focus-visible:outline-none"
            data-testid={`${testIdPrefix}-priority-collapse`}
            onClick={() => view.toggleGroup(SESSION_LIST_PINNED_FOLD_KEY)}
            type="button"
          >
            <Icon
              aria-hidden="true"
              as={ChevronRight}
              className={cn("transition-transform duration-base", !collapsed && "rotate-90")}
              size="sm"
            />
          </button>
        </div>

        {!collapsed ? (
          <div
            className="flex flex-col gap-0.5 pt-0.5"
            data-testid={
              effectiveTab === "pinned" ? `${testIdPrefix}-pinned` : `${testIdPrefix}-needs-you`
            }
            role="tabpanel"
          >
            {effectiveTab === "pinned" && pinned ? (
              pinned.failed && pinned.sessions.length === 0 ? (
                <GroupLoadFailure
                  onRetry={pinned.retry}
                  retryTestId={`${testIdPrefix}-pinned-retry`}
                />
              ) : (
                <SessionListPinnedRows {...props} pinned={pinned} />
              )
            ) : needsYou ? (
              needsYou.failed && needsYou.sessions.length === 0 ? (
                <GroupLoadFailure
                  onRetry={needsYou.retry ?? (() => undefined)}
                  retryTestId={`${testIdPrefix}-needs-you-retry`}
                />
              ) : (
                <SessionListNeedsYouRows
                  collapsedThreads={props.collapsedThreads}
                  currentSessionId={props.currentSessionId}
                  needsYou={needsYou}
                  onSelectSession={props.onSelectSession}
                  onThreadBranchChange={props.onThreadBranchChange}
                  sessionActions={props.sessionActions}
                  subagentThreads={props.subagentThreads}
                  testIdPrefix={testIdPrefix}
                  view={view}
                />
              )
            ) : null}
          </div>
        ) : null}
      </section>
    </SessionListExcludedRowKeysContext>
  );
}

function SessionListNeedsYouRows({
  view,
  needsYou,
  collapsedThreads,
  subagentThreads,
  currentSessionId,
  onThreadBranchChange,
  onSelectSession,
  sessionActions,
  testIdPrefix,
}: {
  view: SessionListViewModel;
  needsYou: SessionListNeedsYouRead;
  collapsedThreads: SessionThreadFoldSet;
  subagentThreads: SessionSubagentFolds;
  currentSessionId?: string;
  onThreadBranchChange: SessionThreadBranchChange;
  onSelectSession: (session: SessionListTarget) => void;
  sessionActions: SessionLifecycleActionHandlers;
  testIdPrefix: string;
}) {
  const threads = buildSessionListThreads(needsYou.sessions, "");
  const ownerOf = view.aggregate ? view.ownerOf : undefined;
  const badgeOf = needsYou.badgeOf ?? view.badgeOf;
  const locationOf = usePinnedSessionLocations(needsYou.sessions, badgeOf, session =>
    sessionComputerReadable(needsYou.computerBySessionId, session)
  );
  const paged = needsYou.more || needsYou.failed;
  const listContent = (
    <SessionListLocationContext value={locationOf}>
      <SessionListBadgeContext value={badgeOf}>
        <div className="flex flex-col gap-0.5">
          <SessionListThreadCatalog
            collapsedThreads={collapsedThreads}
            currentSessionId={currentSessionId}
            threads={threads}
          >
            {threads.map(thread => {
              const computerId = sessionComputerOf(thread.session);
              const rowKey = sessionRowKey({ computerId, sessionId: thread.session.id });
              return (
                <SessionListThread
                  childSessions={thread.childSessions}
                  collapsed={threadCollapsed(thread, collapsedThreads)}
                  currentSessionId={currentSessionId}
                  foldsByDefault={thread.foldsByDefault}
                  key={rowKey}
                  onSelectSession={session => {
                    const targetComputer = sessionComputerOf(session, computerId);
                    onSelectSession(
                      isRemoteComputerId(targetComputer)
                        ? { ...session, computerId: targetComputer }
                        : session
                    );
                  }}
                  onThreadBranchChange={onThreadBranchChange}
                  owner={ownerOf?.(thread.session)}
                  ownerOf={ownerOf}
                  revealed={threadRevealed(thread, collapsedThreads)}
                  session={thread.session}
                  sessionActions={sessionActions}
                  subagentThreads={subagentThreads}
                  testIdPrefix={testIdPrefix}
                  threadFolds={collapsedThreads}
                />
              );
            })}
          </SessionListThreadCatalog>
        </div>
      </SessionListBadgeContext>
    </SessionListLocationContext>
  );
  return (
    <>
      {needsYou.computerBySessionId ? (
        <SessionListComputerContext value={needsYou.computerBySessionId}>
          {listContent}
        </SessionListComputerContext>
      ) : (
        listContent
      )}
      {needsYou.catalog && paged ? (
        <SessionListCatalogNavigation catalog={needsYou.catalog} />
      ) : null}
    </>
  );
}
