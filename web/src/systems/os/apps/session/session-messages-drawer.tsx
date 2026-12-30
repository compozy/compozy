import * as m from "@compozy/i18n/messages/transcript_messages";
import { useLocale } from "@compozy/i18n/react";
import { Button, ResizableDrawer } from "@compozy/ui";
import { ChevronDown, ChevronUp } from "@compozy/ui/icons";
import { use, useRef, type ReactNode } from "react";

import { AgentMessageList } from "@/systems/session/components/agent-messages/agent-message-list";
import {
  AgentMessageIndexContext,
  AgentMessagesDrawerContext,
} from "@/systems/session/contexts/agent-messages-context-value";
import {
  SubagentNavigationContext,
  type SubagentNavigation,
} from "@/systems/session/contexts/session-subagents-context-value";
import type { SessionWindowDrawerStore } from "@/systems/session/contexts/session-window-drawer-store";
import { SessionTranscriptMessagesContext } from "@/systems/session/lib/session-transcript-thread-context-value";
import { SessionTurnOutcomesProvider } from "@/systems/session/lib/session-turn-outcomes-context";
import { SessionTurnOutcomesContext } from "@/systems/session/lib/session-turn-outcomes-context-value";
import { SteerProvenanceProvider } from "@/systems/session/lib/steer-provenance-context";
import { SteerProvenanceContext } from "@/systems/session/lib/steer-provenance-context-value";

import { useSessionMessagesDrawer } from "./hooks/use-session-messages-drawer";

export interface SessionMessagesDrawerProps {
  agentName: string;
  sessionId: string;
  activeTurnId?: string;
  running?: boolean;
  store: SessionWindowDrawerStore;
  openSession: SubagentNavigation["openSession"];
  children: ReactNode;
}

/**
 * Ensures steer provenance and turn outcomes sit above the drawer host when it renders outside
 * `SessionThread`, matching the contexts that `SessionThread` provides to the transcript.
 */
function SessionMessagesTranscriptProviders({
  activeTurnId,
  running,
  children,
}: {
  activeTurnId?: string;
  running?: boolean;
  children: ReactNode;
}) {
  const existingProvenance = use(SteerProvenanceContext);
  const existingTurnOutcomes = use(SessionTurnOutcomesContext);
  let node = children;
  if (existingProvenance === null) {
    node = <SteerProvenanceProvider>{node}</SteerProvenanceProvider>;
  }
  if (existingTurnOutcomes === null) {
    node = (
      <SessionTurnOutcomesProvider activeTurnId={activeTurnId} running={running}>
        {node}
      </SessionTurnOutcomesProvider>
    );
  }
  return node;
}

function SessionMessagesDrawerHost({
  agentName,
  sessionId,
  store,
  openSession,
  children,
}: Omit<SessionMessagesDrawerProps, "activeTurnId" | "running">) {
  const locale = useLocale();
  const hostRef = useRef<HTMLDivElement>(null);
  const drawer = useSessionMessagesDrawer({ agentName, sessionId, store, openSession, hostRef });
  const previousLabel = m.transcript_messages_agent_previous_mark({}, { locale });
  const nextLabel = m.transcript_messages_agent_next_mark({}, { locale });

  return (
    <AgentMessagesDrawerContext value={store}>
      <AgentMessageIndexContext value={drawer.index}>
        <ResizableDrawer
          open={drawer.open}
          onOpenChange={drawer.onOpenChange}
          width={drawer.width}
          onWidthChange={drawer.onWidthChange}
          minWidth={420}
          maxWidth={760}
          inlineBreakpoint={960}
          breakpointBasis="container"
          modal={false}
          returnFocus={drawer.returnFocus}
          title={
            <span className="flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-0.5">
              <span className="truncate">{drawer.titleText}</span>
              {drawer.timeRange ? (
                <span className="shrink-0 text-transcript-meta font-normal text-subtle tabular-nums">
                  {drawer.timeRange}
                </span>
              ) : null}
            </span>
          }
          actions={
            <>
              <Button
                type="button"
                aria-label={previousLabel}
                title={previousLabel}
                disabled={!drawer.canGoPrevious}
                onClick={drawer.onPreviousMark}
                size="icon-sm"
                variant="quiet"
              >
                <ChevronUp aria-hidden="true" />
              </Button>
              <Button
                type="button"
                aria-label={nextLabel}
                title={nextLabel}
                disabled={!drawer.canGoNext}
                onClick={drawer.onNextMark}
                size="icon-sm"
                variant="quiet"
              >
                <ChevronDown aria-hidden="true" />
              </Button>
            </>
          }
          content={
            drawer.target ? (
              <div
                className="flex min-h-0 flex-1 flex-col overflow-hidden"
                data-testid="session-messages-drawer"
              >
                <SubagentNavigationContext value={drawer.navigation}>
                  <AgentMessageList
                    index={drawer.index}
                    messages={drawer.messages}
                    agentName={agentName}
                    target={drawer.target}
                    older={drawer.older}
                    onTarget={drawer.onTarget}
                    onView={drawer.onView}
                  />
                </SubagentNavigationContext>
              </div>
            ) : null
          }
        >
          <div className="contents" ref={hostRef}>
            {children}
          </div>
        </ResizableDrawer>
      </AgentMessageIndexContext>
    </AgentMessagesDrawerContext>
  );
}

/**
 * The agent messages drawer of a session window (`_uiux.md` S2): shares the window's single
 * drawer store with the subagent drawer and side chat, provides `AgentMessagesDrawerContext` and
 * `AgentMessageIndexContext` around the window content, and renders `AgentMessageList` beside
 * the transcript (or over it below 960 px).
 */
export function SessionMessagesDrawer({
  activeTurnId,
  agentName,
  children,
  openSession,
  running = false,
  sessionId,
  store,
}: SessionMessagesDrawerProps) {
  const hasTranscript = use(SessionTranscriptMessagesContext) !== undefined;
  if (!hasTranscript) {
    return (
      <AgentMessagesDrawerContext value={store}>
        <AgentMessageIndexContext value={null}>{children}</AgentMessageIndexContext>
      </AgentMessagesDrawerContext>
    );
  }
  return (
    <SessionMessagesTranscriptProviders activeTurnId={activeTurnId} running={running}>
      <SessionMessagesDrawerHost
        agentName={agentName}
        openSession={openSession}
        sessionId={sessionId}
        store={store}
      >
        {children}
      </SessionMessagesDrawerHost>
    </SessionMessagesTranscriptProviders>
  );
}
