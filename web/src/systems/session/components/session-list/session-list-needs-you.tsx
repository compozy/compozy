import type { ReactNode } from "react";
import { MarkAllNeedsSeen } from "./mark-all-needs-seen";
import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { ChevronRight, Pin } from "@compozy/ui/icons";

import { Icon, StateGlyph, cn } from "@compozy/ui";

import { isRemoteComputerId } from "@/lib/computer-scope";

import { SessionListExcludedLabelGroupContext } from "../../contexts/session-list-excluded-label-group-context";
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
import { SessionListAlwaysOnShelf } from "./session-list-always-on-shelf";
import { SessionListThread } from "./session-list-thread";
import { SessionListThreadCatalog } from "./session-list-thread-catalog";

export interface SessionListPriorityTabsProps extends SessionListPinnedProps {
  needsYou?: SessionListNeedsYouRead;
  activeTab: SessionListTopTab;
  onSelectTab: (tab: SessionListTopTab) => void;
}

function readHasVisibleRows(
  read:
    | { loading: boolean; sessions: readonly unknown[]; more: boolean; failed?: boolean }
    | undefined
): boolean {
  return Boolean(read && !read.loading && (read.sessions.length > 0 || read.more || read.failed));
}

function PriorityTabsBar({
  action,
  effectiveTab,
  hasPinned,
  collapsed,
  needsYouCount,
  pinnedCount,
  testIdPrefix,
  onSelectTab,
  onToggleCollapse,
}: {
  action?: ReactNode;
  effectiveTab: SessionListTopTab;
  hasPinned: boolean;
  collapsed: boolean;
  needsYouCount: number | string | null;
  pinnedCount: number | string | null;
  testIdPrefix: string;
  onSelectTab: (tab: SessionListTopTab) => void;
  onToggleCollapse: () => void;
}) {
  const locale = useLocale();

  const selectTab = (tab: SessionListTopTab) => {
    onSelectTab(tab);
    if (collapsed) onToggleCollapse();
  };
  return (
    <div className="sticky top-0 z-10 flex min-w-0 items-center gap-1 bg-sunken py-1">
      <div
        aria-label={m.session_sidebar_priority_views({}, { locale })}
        className="flex min-w-0 flex-1 items-center gap-0.5 p-0.5"
        role="group"
      >
        <button
          aria-pressed={effectiveTab === "needs_you"}
          className={cn(
            "flex min-h-6.5 min-w-0 flex-auto cursor-pointer items-center justify-center gap-1 rounded-sm px-1.5 text-eyebrow font-medium whitespace-nowrap transition-colors outline-none focus-visible:shadow-focus-ring",
            effectiveTab === "needs_you"
              ? "bg-selected text-fg"
              : "text-subtle hover:bg-surface-2 hover:text-fg-2"
          )}
          data-testid={`${testIdPrefix}-tab-needs-you`}
          onClick={() => selectTab("needs_you")}
          type="button"
        >
          <StateGlyph size="sm" state="attention" still />
          <span className="truncate">{m.session_sidebar_needs_you({}, { locale })}</span>
          {needsYouCount !== null ? (
            <span className="shrink-0 text-micro text-subtle tabular-nums">{needsYouCount}</span>
          ) : null}
        </button>

        {hasPinned ? (
          <button
            aria-pressed={effectiveTab === "pinned"}
            className={cn(
              "flex min-h-6.5 min-w-0 flex-auto cursor-pointer items-center justify-center gap-1 rounded-sm px-1.5 text-eyebrow font-medium whitespace-nowrap transition-colors outline-none focus-visible:shadow-focus-ring",
              effectiveTab === "pinned"
                ? "bg-selected text-fg"
                : "text-subtle hover:bg-surface-2 hover:text-fg-2"
            )}
            data-testid={`${testIdPrefix}-tab-pinned`}
            onClick={() => selectTab("pinned")}
            type="button"
          >
            <Icon aria-hidden="true" as={Pin} className="shrink-0 text-subtle" size="sm" />
            <span className="truncate">{m.session_sidebar_pinned_2({}, { locale })}</span>
            {pinnedCount !== null ? (
              <span className="shrink-0 text-micro text-subtle tabular-nums">{pinnedCount}</span>
            ) : null}
          </button>
        ) : null}
      </div>

      {action}
      <button
        aria-expanded={!collapsed}
        aria-label={
          collapsed
            ? m.session_sidebar_expand_priority_section({}, { locale })
            : m.session_sidebar_collapse_priority_section({}, { locale })
        }
        className="grid size-6 shrink-0 cursor-pointer place-items-center rounded-sm text-subtle transition-colors hover:bg-surface-2 hover:text-fg focus-visible:shadow-focus-ring focus-visible:outline-none"
        data-testid={`${testIdPrefix}-priority-collapse`}
        onClick={onToggleCollapse}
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
  );
}

function PriorityTabPanel({
  props,
  effectiveTab,
  pinned,
  needsYou,
}: {
  props: SessionListPriorityTabsProps;
  effectiveTab: SessionListTopTab;
  pinned: MultiComputerPinnedRead | undefined;
  needsYou: SessionListNeedsYouRead | undefined;
}) {
  const { testIdPrefix } = props;
  if (effectiveTab === "pinned" && pinned) {
    return pinned.failed && pinned.sessions.length === 0 ? (
      <GroupLoadFailure onRetry={pinned.retry} retryTestId={`${testIdPrefix}-pinned-retry`} />
    ) : (
      <SessionListPinnedRows {...props} pinned={pinned} />
    );
  }
  if (!needsYou) return null;
  if (needsYou.failed && needsYou.sessions.length === 0) {
    return (
      <GroupLoadFailure
        onRetry={needsYou.retry ?? (() => undefined)}
        retryTestId={`${testIdPrefix}-needs-you-retry`}
      />
    );
  }
  return (
    <SessionListNeedsYouRows
      selection={props.selection}
      collapsedThreads={props.collapsedThreads}
      currentSessionId={props.currentSessionId}
      needsYou={needsYou}
      onSelectSession={props.onSelectSession}
      onThreadBranchChange={props.onThreadBranchChange}
      sessionActions={props.sessionActions}
      subagentThreads={props.subagentThreads}
      testIdPrefix={testIdPrefix}
      view={props.view}
    />
  );
}

/**
 * The top tabs sit outside every lower-list section, so their rows show every assigned label and
 * no row the lower list hides from them.
 */
export function SessionListPriorityTabs(props: SessionListPriorityTabsProps) {
  return (
    <SessionListExcludedLabelGroupContext value={null}>
      <SessionListExcludedRowKeysContext value={null}>
        <SessionListPriorityTabsContent {...props} />
      </SessionListExcludedRowKeysContext>
    </SessionListExcludedLabelGroupContext>
  );
}

/**
 * Mutually exclusive `Needs you` | `Pinned` top tabbed section (`_uiux.md` S1, `US-003` AC-3.2):
 * - When `Needs you` has no rows (or is suppressed under `Sort by: Attention first`, or on the
 *   dedicated `Pinned` shelf), delegates directly to `SessionListPinned` so existing Pinned header
 *   geometry and focus semantics stay unchanged.
 * - When `Needs you` has rows, renders a side-by-side mutually exclusive tab bar (`Needs you` |
 *   `Pinned`) with tabular counts and a trailing collapse chevron, fitting cleanly at `240px`.
 */
function SessionListPriorityTabsContent(props: SessionListPriorityTabsProps) {
  const { view, pinnedOverride, needsYou, activeTab, testIdPrefix, shelf = false } = props;
  const pinned: MultiComputerPinnedRead | undefined = pinnedOverride ?? view.pinned;
  if (shelf && view.shelf === "always_on") {
    return pinned && !pinned.loading ? (
      <SessionListAlwaysOnShelf
        {...props}
        pinned={pinned}
        testId={`${testIdPrefix}-always-on-agents`}
      />
    ) : null;
  }
  const hasNeedsYou = priorityTabsHaveNeedsYou(view, needsYou, shelf);
  if (shelf || !hasNeedsYou) {
    return <SessionListPinned {...props} />;
  }
  const hasPinned = readHasVisibleRows(pinned);
  const effectiveTab = resolveEffectiveTopTab(activeTab, hasNeedsYou, hasPinned);
  if (!effectiveTab) return null;
  return (
    <SessionListPriorityTabsSection
      effectiveTab={effectiveTab}
      hasPinned={hasPinned}
      pinned={pinned}
      props={props}
    />
  );
}

/** Whether the top tabs show `Needs you`: off a shelf, unsuppressed by the sort, with visible rows. */
function priorityTabsHaveNeedsYou(
  view: SessionListPriorityTabsProps["view"],
  needsYou: SessionListPriorityTabsProps["needsYou"],
  shelf: boolean
) {
  return (
    !shelf && sessionListShowNeedsYouTab(view.shelf, view.sort) && readHasVisibleRows(needsYou)
  );
}

/** The side-by-side `Needs you` | `Pinned` tab bar and the active tab's panel. */
function SessionListPriorityTabsSection({
  effectiveTab,
  hasPinned,
  pinned,
  props,
}: {
  effectiveTab: SessionListTopTab;
  hasPinned: boolean;
  pinned: MultiComputerPinnedRead | undefined;
  props: SessionListPriorityTabsProps;
}) {
  const locale = useLocale();
  const { view, needsYou, onSelectTab, filtering, testIdPrefix } = props;
  const collapsed = view.collapsedGroupKeys.has(SESSION_LIST_PINNED_FOLD_KEY);
  const needsYouCount = needsYou ? sessionListNeedsYouCount(needsYou, filtering, locale) : null;
  const pinnedCount = pinned ? sessionListPinnedCount(pinned, filtering, locale) : null;

  return (
    <section
      aria-label={
        effectiveTab === "needs_you"
          ? m.session_sidebar_needs_you({}, { locale })
          : m.session_sidebar_pinned_2({}, { locale })
      }
      className={cn(
        "flex shrink-0 flex-col gap-0.5",
        collapsed ? "pb-1" : "mb-1 border-b border-line pb-2"
      )}
      data-active-tab={effectiveTab}
      data-collapsed={collapsed ? "true" : undefined}
      data-testid={`${testIdPrefix}-priority-tabs`}
    >
      <PriorityTabsBar
        action={
          effectiveTab === "needs_you" && !view.readOnly && needsYou?.sessions.length ? (
            <MarkAllNeedsSeen view={view} read={needsYou} filtering={filtering} />
          ) : null
        }
        collapsed={collapsed}
        effectiveTab={effectiveTab}
        hasPinned={hasPinned}
        needsYouCount={needsYouCount}
        onSelectTab={onSelectTab}
        onToggleCollapse={() => view.toggleGroup(SESSION_LIST_PINNED_FOLD_KEY)}
        pinnedCount={pinnedCount}
        testIdPrefix={testIdPrefix}
      />

      {!collapsed ? (
        <div
          className="flex flex-col gap-0.5 pt-0.5"
          data-testid={
            effectiveTab === "pinned" ? `${testIdPrefix}-pinned` : `${testIdPrefix}-needs-you`
          }
        >
          <PriorityTabPanel
            effectiveTab={effectiveTab}
            needsYou={needsYou}
            pinned={pinned}
            props={props}
          />
        </div>
      ) : null}
    </section>
  );
}

function SessionListNeedsYouRows({
  selection,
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
  selection?: SessionListPinnedProps["selection"];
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
  const locale = useLocale();

  const threads = buildSessionListThreads(needsYou.sessions, "", undefined, locale);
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
                  selection={selection}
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
