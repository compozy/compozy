import { ChevronRight, ListChecks } from "@compozy/ui/icons";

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
import { useSessionLaterDetails } from "@/systems/session/hooks/use-session-later-details";
import { sessionBadgeSignal } from "@/systems/session/lib/session-badge";
import { sessionWaitingOn } from "@/systems/session/lib/session-pull-request";
import { rowMeta } from "@/systems/session/lib/session-row-meta";
import { SESSION_ENTRY_PRELOAD_FIXTURE } from "@/systems/session/mocks/session-row-fixtures";
import { boardRuntimeFixture } from "@/systems/session/mocks/sessions-board-view-fixtures";
import type { SessionPayload } from "@/systems/session/types";

export interface SpecConductorRowProps {
  session: SessionPayload;
  current: boolean;
  descendantsRunning?: boolean;
  summaryText: string;
  childCount: number;
  branchId: string;
  expanded: boolean;
  onSelect: () => void;
  onToggleExpand: () => void;
}

/**
 * Conductor row matching host `AnnotatedParentRow` anatomy: one leading status mark,
 * title and compact time on line 1; agent avatar, provider mark, and trailing child summary
 * fold button with `list-checks` icon on line 2.
 */
export function SpecConductorRow({
  session,
  current,
  descendantsRunning,
  summaryText,
  childCount,
  branchId,
  expanded,
  onSelect,
  onToggleExpand,
}: SpecConductorRowProps) {
  const title = useSessionDisplayTitle(session);
  const runtime = boardRuntimeFixture(session);
  const signal = sessionBadgeSignal(session.badge, sessionWaitingOn(session));
  const { keyboardFocus, focusHandlers } = useKeyboardFocusToken();
  const agent = useAgentIdentityView(session.agent_name, {
    computerId: session.computerId,
    workspace: session.workspace_id,
    profile: session.profile_name,
  });
  const details = useSessionLaterDetails(session);
  const meta = rowMeta({
    details,
    session,
    agentLabel: session.agent_name ? agent.label : "",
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
            session={session}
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
        session={session}
        testId={`spec-rail-session-${session.id}`}
        title={title}
      />
      <SessionRowEndSlot actions={null} session={session} />
      <span className={cn(SESSION_ROW_META_FRAME, "gap-1.5")}>
        <span className={cn(SESSION_ROW_WHO_FRAME, "flex-none")}>
          {session.agent_name ? (
            <SessionListAgentMark
              appearance={agent.appearance}
              label={agent.label}
              onClick={onSelect}
              sessionId={session.id}
            />
          ) : null}
          <SessionListProviderMark
            delay={SESSION_ROW_MARK_TOOLTIP_DELAY}
            keyboardFocus={keyboardFocus}
            onClick={onSelect}
            runtime={runtime}
            sessionId={session.id}
          />
        </span>
        <span className={cn(SESSION_ROW_TRAILING_FRAME, "min-w-0 flex-1 justify-end")}>
          <button
            aria-controls={branchId}
            aria-expanded={childCount > 0 ? expanded : undefined}
            aria-label={childCount > 0 ? `Toggle ${summaryText}` : summaryText}
            className={cn(
              "inline-flex h-5 max-w-full min-w-0 items-center gap-1 rounded-pill px-1 text-micro text-subtle tabular-nums outline-none",
              "transition-colors duration-fast ease-out hover:bg-surface-2 hover:text-fg focus-visible:shadow-focus-ring motion-reduce:transition-none",
              childCount === 0 && "cursor-default hover:bg-transparent hover:text-subtle"
            )}
            data-testid="spec-rail-conductor-fold"
            onClick={event => {
              event.stopPropagation();
              if (childCount > 0) onToggleExpand();
            }}
            type="button"
          >
            <ListChecks aria-hidden="true" className="size-3 shrink-0 text-muted-foreground" />
            <span className="truncate">{summaryText}</span>
            {childCount > 0 ? (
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
