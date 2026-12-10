/**
 * Swarm lead row for `SwarmRail`, matching host `AnnotatedParentRow` anatomy:
 * line 1 holds one leading status dot before the title and the compact elapsed slot;
 * line 2 holds the full agent avatar, runtime mark, and the single trailing summary
 * ("7 members · 1 needs you" or "No live members") with no second status dot.
 */
import { ChevronRight, Network } from "@compozy/ui/icons";

import { cn } from "@compozy/ui";

import { useAgentIdentityView } from "@/systems/agent/hooks/use-agent-identity-view";
import { SessionListAgentMark } from "@/systems/session/components/session-list/session-list-agent-mark";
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
import { useKeyboardFocusToken } from "@/systems/session/hooks/use-keyboard-focus-token";
import { useSessionDisplayTitle } from "@/systems/session/hooks/use-session-display-title";
import { sessionBadgeSignal } from "@/systems/session/lib/session-badge";
import { sessionWaitingOn } from "@/systems/session/lib/session-pull-request";
import { rowMeta } from "@/systems/session/lib/session-row-meta";
import { SESSION_ENTRY_PRELOAD_FIXTURE } from "@/systems/session/mocks/session-row-fixtures";
import { boardRuntimeFixture } from "@/systems/session/mocks/sessions-board-view-fixtures";
import type { SessionPayload } from "@/systems/session/types";

import { SWARM_NOW_MS } from "./fixtures/time";
import { alignIsoToWallClock } from "./swarm-time-format";

export interface SwarmLeadRowProps {
  session: SessionPayload;
  current: boolean;
  descendantsRunning?: boolean;
  summaryText: string;
  liveCount: number;
  branchId: string;
  expanded: boolean;
  onSelect: () => void;
  onToggleExpand: () => void;
  wallNowMs: number;
  referenceMs?: number;
}

export function SwarmLeadRow({
  session,
  current,
  descendantsRunning,
  summaryText,
  liveCount,
  branchId,
  expanded,
  onSelect,
  onToggleExpand,
  wallNowMs,
  referenceMs = SWARM_NOW_MS,
}: SwarmLeadRowProps) {
  const pinnedSession: SessionPayload = {
    ...session,
    created_at: alignIsoToWallClock(session.created_at, wallNowMs, referenceMs),
    updated_at: alignIsoToWallClock(session.updated_at, wallNowMs, referenceMs),
  };
  const title = useSessionDisplayTitle(pinnedSession);
  const runtime = boardRuntimeFixture(pinnedSession);
  const signal = sessionBadgeSignal(pinnedSession.badge, sessionWaitingOn(pinnedSession));
  const { keyboardFocus, focusHandlers } = useKeyboardFocusToken();
  const agent = useAgentIdentityView(pinnedSession.agent_name, {
    computerId: pinnedSession.computerId,
    workspace: pinnedSession.workspace_id,
    profile: pinnedSession.profile_name,
  });
  const meta = rowMeta({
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
        testId={`swarm-rail-session-${pinnedSession.id}`}
        title={title}
      />
      <SessionRowEndSlot actions={null} session={pinnedSession} />
      <span className={cn(SESSION_ROW_META_FRAME, "gap-1.5")}>
        <span className={cn(SESSION_ROW_WHO_FRAME, "flex-none")}>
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
        </span>
        <span className={cn(SESSION_ROW_TRAILING_FRAME, "min-w-0 flex-1 justify-end")}>
          <button
            aria-controls={branchId}
            aria-expanded={liveCount > 0 ? expanded : undefined}
            aria-label={liveCount > 0 ? `Toggle ${summaryText}` : summaryText}
            className={cn(
              "inline-flex h-5 max-w-full min-w-0 items-center gap-1 rounded-pill px-1 text-micro text-subtle tabular-nums outline-none",
              "transition-colors duration-fast ease-out hover:bg-surface-2 hover:text-fg focus-visible:shadow-focus-ring motion-reduce:transition-none",
              liveCount === 0 && "cursor-default hover:bg-transparent hover:text-subtle"
            )}
            data-testid="swarm-rail-lead-fold"
            onClick={event => {
              event.stopPropagation();
              if (liveCount > 0) onToggleExpand();
            }}
            type="button"
          >
            <Network aria-hidden="true" className="size-3 shrink-0 text-muted-foreground" />
            <span className="truncate">{summaryText}</span>
            {liveCount > 0 ? (
              <ChevronRight
                aria-hidden="true"
                className={cn(
                  "size-3 shrink-0 transition-transform duration-base ease-out motion-reduce:transition-none",
                  expanded && "rotate-90"
                )}
              />
            ) : null}
          </button>
        </span>
      </span>
    </div>
  );
}
