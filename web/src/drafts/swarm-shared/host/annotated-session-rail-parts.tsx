/**
 * Subcomponents of `AnnotatedSessionRail`:
 * - `AnnotatedRowShell`: shared row frame matching `SessionListRowView` geometry with one
 *   leading status dot on line 1 and customizable line 2 meta/trailing slots.
 * - `AnnotatedParentRow`: lead/parent row showing avatar, runtime mark, and extension summary.
 * - `AnnotatedFoldableChildRow`: child row with a `+N` fold chip showing neutral model text
 *   (no amber state text competing with the leading dot or truncating before `+N`).
 * - `PureSessionRow`: standard `SessionListRowView` wrapper for plain sessions and leaf rows.
 * - `NestedChildNode`: recursive nested child branch with inset match ring and urgency escalation.
 */
import { ChevronRight, type LucideIcon } from "@compozy/ui/icons";
import { useState, type ReactNode } from "react";

import { TreeBranch, TreeBranchNode, cn } from "@compozy/ui";

import { useAgentIdentityView } from "@/systems/agent/hooks/use-agent-identity-view";
import { SessionListAgentMark } from "@/systems/session/components/session-list/session-list-agent-mark";
import { SessionListBranch } from "@/systems/session/components/session-list/session-list-branch";
import { SessionListProviderMark } from "@/systems/session/components/session-list/session-list-provider-mark";
import {
  SESSION_ROW_FRAME,
  SESSION_ROW_MARK_TOOLTIP_DELAY,
  SESSION_ROW_META_FRAME,
  SESSION_ROW_TRAILING_FRAME,
  SESSION_ROW_WHO_FRAME,
} from "@/systems/session/components/session-list/session-list-row-frame";
import {
  SessionRowBadgeMark,
  SessionRowEndSlot,
  SessionRowTarget,
} from "@/systems/session/components/session-list/session-list-row-parts";
import { SessionListRowView } from "@/systems/session/components/session-list/session-list-row-view";
import { useKeyboardFocusToken } from "@/systems/session/hooks/use-keyboard-focus-token";
import { useSessionDisplayTitle } from "@/systems/session/hooks/use-session-display-title";
import { useSessionLaterDetails } from "@/systems/session/hooks/use-session-later-details";
import { sessionBadgeSignal } from "@/systems/session/lib/session-badge";
import { sessionWaitingOn } from "@/systems/session/lib/session-pull-request";
import { rowMeta } from "@/systems/session/lib/session-row-meta";
import {
  SESSION_ENTRY_PRELOAD_FIXTURE,
  sessionLifecycleActionsFixture,
} from "@/systems/session/mocks/session-row-fixtures";
import { boardRuntimeFixture } from "@/systems/session/mocks/sessions-board-view-fixtures";
import type { SessionPayload } from "@/systems/session/types";

import { SWARM_NOW_MS } from "../fixtures/time";
import { alignIsoToWallClock } from "../swarm-time-format";
import { mostUrgentChildSignal, type AnnotatedChildItem } from "./host-model";

const LIFECYCLE_ACTIONS = sessionLifecycleActionsFixture();

function pinSessionTime(
  session: SessionPayload,
  wallNowMs: number,
  referenceMs = SWARM_NOW_MS
): SessionPayload {
  return {
    ...session,
    created_at: alignIsoToWallClock(session.created_at, wallNowMs, referenceMs),
    updated_at: alignIsoToWallClock(session.updated_at, wallNowMs, referenceMs),
  };
}

function AnnotatedRowShell({
  session,
  current,
  descendantsRunning,
  onSelect,
  wallNowMs,
  referenceMs,
  whoExtra,
  trailing,
  trailingClassName,
}: {
  session: SessionPayload;
  current: boolean;
  descendantsRunning?: boolean;
  onSelect: () => void;
  wallNowMs: number;
  referenceMs?: number;
  whoExtra?: (modelLabel: string | undefined) => ReactNode;
  trailing: ReactNode;
  trailingClassName?: string;
}) {
  const pinnedSession = pinSessionTime(session, wallNowMs, referenceMs);
  const title = useSessionDisplayTitle(pinnedSession);
  const runtime = boardRuntimeFixture(pinnedSession);
  const signal = sessionBadgeSignal(pinnedSession.badge, sessionWaitingOn(pinnedSession));
  const { keyboardFocus, focusHandlers } = useKeyboardFocusToken();
  const agent = useAgentIdentityView(pinnedSession.agent_name, {
    computerId: pinnedSession.computerId,
    workspace: pinnedSession.workspace_id,
    profile: pinnedSession.profile_name,
  });
  const details = useSessionLaterDetails(pinnedSession);
  const meta = rowMeta({
    details,
    session: pinnedSession,
    agentLabel: pinnedSession.agent_name ? agent.label : "",
    runtime,
    signal,
    orphanedSubagent: false,
  });

  return (
    <div
      className={cn(
        SESSION_ROW_FRAME,
        "group/session-row transition-colors hover:bg-surface-2 has-[[data-slot=session-row-target]:focus-visible]:shadow-focus-ring",
        current && "bg-selected"
      )}
      data-slot="session-list-row"
    >
      <SessionRowTarget
        badgeMark={
          <SessionRowBadgeMark
            descendantsRunning={descendantsRunning}
            selection={undefined}
            session={pinnedSession}
          />
        }
        current={current}
        emphasized={signal.attention === "needs-you" || current}
        focusHandlers={focusHandlers}
        meta={meta}
        onClick={onSelect}
        preloadHandlers={SESSION_ENTRY_PRELOAD_FIXTURE}
        selected={false}
        selection={undefined}
        session={pinnedSession}
        testId={`host-rail-session-${pinnedSession.id}`}
        title={title}
      />
      <SessionRowEndSlot actions={null} session={pinnedSession} />
      <span className={cn(SESSION_ROW_META_FRAME, "gap-1.5")}>
        <span className={cn(SESSION_ROW_WHO_FRAME, whoExtra ? "min-w-0 flex-1" : "flex-none")}>
          {pinnedSession.agent_name ? (
            <SessionListAgentMark
              appearance={agent.appearance}
              label={agent.label}
              onClick={onSelect}
              sessionId={pinnedSession.id}
            />
          ) : null}
          <SessionListProviderMark
            delay={SESSION_ROW_MARK_TOOLTIP_DELAY}
            keyboardFocus={keyboardFocus}
            onClick={onSelect}
            runtime={runtime}
            sessionId={pinnedSession.id}
          />
          {whoExtra?.(runtime.model ?? undefined)}
        </span>
        <span className={cn(SESSION_ROW_TRAILING_FRAME, trailingClassName)}>{trailing}</span>
      </span>
    </div>
  );
}

const FOLD_CHEVRON_CLASS =
  "size-3 shrink-0 transition-transform duration-base ease-out motion-reduce:transition-none";

const FOLD_BUTTON_BASE_CLASS =
  "inline-flex h-5 items-center gap-1 rounded-pill text-micro text-subtle tabular-nums outline-none transition-colors duration-fast ease-out hover:bg-surface-2 hover:text-fg focus-visible:shadow-focus-ring motion-reduce:transition-none";

export function AnnotatedParentRow({
  session,
  current,
  descendantsRunning,
  panelIcon: PanelIcon,
  summaryText,
  liveCount,
  branchId,
  expanded,
  onSelect,
  onToggleExpand,
  wallNowMs,
  referenceMs,
}: {
  session: SessionPayload;
  current: boolean;
  descendantsRunning?: boolean;
  panelIcon: LucideIcon;
  summaryText: string;
  liveCount: number;
  branchId: string;
  expanded: boolean;
  onSelect: () => void;
  onToggleExpand: () => void;
  wallNowMs: number;
  referenceMs?: number;
}) {
  return (
    <AnnotatedRowShell
      current={current}
      descendantsRunning={descendantsRunning}
      onSelect={onSelect}
      referenceMs={referenceMs}
      session={session}
      trailing={
        <button
          aria-controls={branchId}
          aria-expanded={liveCount > 0 ? expanded : undefined}
          aria-label={liveCount > 0 ? `Toggle ${summaryText}` : summaryText}
          className={cn(
            FOLD_BUTTON_BASE_CLASS,
            "max-w-full min-w-0 px-1",
            liveCount === 0 && "cursor-default hover:bg-transparent hover:text-subtle"
          )}
          data-testid="host-rail-parent-fold"
          onClick={event => {
            event.stopPropagation();
            if (liveCount > 0) onToggleExpand();
          }}
          type="button"
        >
          <PanelIcon aria-hidden="true" className="size-3 shrink-0 text-muted-foreground" />
          <span className="truncate">{summaryText}</span>
          {liveCount > 0 ? (
            <ChevronRight
              aria-hidden="true"
              className={cn(FOLD_CHEVRON_CLASS, expanded && "rotate-90")}
            />
          ) : null}
        </button>
      }
      trailingClassName="min-w-0 flex-1 justify-end"
      wallNowMs={wallNowMs}
    />
  );
}

export function PureSessionRow({
  session,
  current,
  trailing,
  onSelect,
  descendantsRunning,
  wallNowMs,
  referenceMs,
}: {
  session: SessionPayload;
  current: boolean;
  trailing?: ReactNode;
  onSelect: () => void;
  descendantsRunning?: boolean;
  wallNowMs: number;
  referenceMs?: number;
}) {
  const pinnedSession = pinSessionTime(session, wallNowMs, referenceMs);
  return (
    <SessionListRowView
      current={current}
      descendantsRunning={descendantsRunning}
      onSelect={onSelect}
      preloadHandlers={SESSION_ENTRY_PRELOAD_FIXTURE}
      runtime={boardRuntimeFixture(pinnedSession)}
      session={pinnedSession}
      sessionActions={LIFECYCLE_ACTIONS}
      showActions={false}
      testIdPrefix="host-rail"
      trailing={trailing}
    />
  );
}

/** While folded, the row's own badge carries the most urgent nested escalation. */
function escalatedNestedSession(
  item: AnnotatedChildItem,
  nestedItems: readonly AnnotatedChildItem[],
  expanded: boolean
): SessionPayload {
  if (expanded) return item.session;
  const nestedUrgent = mostUrgentChildSignal(nestedItems);
  if (nestedUrgent === "attention" && item.session.badge !== "waiting-for-input") {
    return { ...item.session, badge: "waiting-for-input" };
  }
  if (nestedUrgent === "failed" && !item.needsYou) {
    return { ...item.session, badge: "failed" };
  }
  return item.session;
}

function nestedModelLabel(modelLabel: string | null | undefined): ReactNode {
  return modelLabel ? (
    <span className="min-w-0 truncate text-micro text-subtle">{modelLabel}</span>
  ) : null;
}

/** Search matches get an inset ring around the row. */
function matchRingClass(matched: boolean): string {
  return cn("rounded-md", matched && "ring-1 ring-inset ring-line-strong");
}

function NestedFoldButton({
  item,
  count,
  branchId,
  expanded,
  onToggle,
}: {
  item: AnnotatedChildItem;
  count: number;
  branchId: string;
  expanded: boolean;
  onToggle: () => void;
}) {
  return (
    <button
      aria-controls={branchId}
      aria-expanded={expanded}
      aria-label={`Toggle ${count} nested ${count === 1 ? "session" : "sessions"} under ${item.displayName}`}
      className={cn(FOLD_BUTTON_BASE_CLASS, "shrink-0 px-1.5")}
      data-testid={`host-rail-nested-toggle-${item.id}`}
      onClick={event => {
        event.stopPropagation();
        onToggle();
      }}
      type="button"
    >
      <span>+{count}</span>
      <ChevronRight
        aria-hidden="true"
        className={cn(FOLD_CHEVRON_CLASS, expanded && "rotate-90")}
      />
    </button>
  );
}

function NestedBranch({
  branchId,
  nestedItems,
  expanded,
  matchedIds,
  currentSessionId,
  onSelect,
  wallNowMs,
}: {
  branchId: string;
  nestedItems: readonly AnnotatedChildItem[];
  expanded: boolean;
  matchedIds: ReadonlySet<string>;
  currentSessionId: string;
  onSelect: (sessionId: string) => void;
  wallNowMs: number;
}) {
  return (
    <div id={branchId}>
      <SessionListBranch
        render={() => (
          <TreeBranch>
            {nestedItems.map(child => (
              <TreeBranchNode key={child.id}>
                <div className={matchRingClass(matchedIds.has(child.id))}>
                  <PureSessionRow
                    current={currentSessionId === child.session.id}
                    onSelect={() => onSelect(child.session.id)}
                    session={child.session}
                    wallNowMs={wallNowMs}
                  />
                </div>
              </TreeBranchNode>
            ))}
          </TreeBranch>
        )}
        segment={expanded ? "children" : null}
      />
    </div>
  );
}

export function NestedChildNode({
  item,
  nestedItems,
  defaultOpen,
  forceOpen,
  matchedIds,
  currentSessionId,
  onSelect,
  wallNowMs,
}: {
  item: AnnotatedChildItem;
  nestedItems: readonly AnnotatedChildItem[];
  defaultOpen: boolean;
  forceOpen: boolean;
  matchedIds: ReadonlySet<string>;
  currentSessionId: string;
  onSelect: (sessionId: string) => void;
  wallNowMs: number;
}) {
  const [open, setOpen] = useState(defaultOpen);
  const expanded = forceOpen || open;
  const escalatedSession = escalatedNestedSession(item, nestedItems, expanded);
  const branchId = `host-rail-nested-${item.id}`;
  const current = currentSessionId === item.session.id;

  if (nestedItems.length === 0) {
    return (
      <TreeBranchNode>
        <div className={matchRingClass(matchedIds.has(item.id))}>
          <PureSessionRow
            current={current}
            onSelect={() => onSelect(item.session.id)}
            session={escalatedSession}
            wallNowMs={wallNowMs}
          />
        </div>
      </TreeBranchNode>
    );
  }

  return (
    <TreeBranchNode>
      <div className={matchRingClass(matchedIds.has(item.id))}>
        <AnnotatedRowShell
          current={current}
          descendantsRunning={nestedItems.some(child => child.working)}
          onSelect={() => onSelect(item.session.id)}
          session={escalatedSession}
          trailing={
            <NestedFoldButton
              branchId={branchId}
              count={nestedItems.length}
              expanded={expanded}
              item={item}
              onToggle={() => setOpen(prev => !prev)}
            />
          }
          trailingClassName="shrink-0"
          wallNowMs={wallNowMs}
          whoExtra={nestedModelLabel}
        />
      </div>
      <NestedBranch
        branchId={branchId}
        currentSessionId={currentSessionId}
        expanded={expanded}
        matchedIds={matchedIds}
        nestedItems={nestedItems}
        onSelect={onSelect}
        wallNowMs={wallNowMs}
      />
    </TreeBranchNode>
  );
}
