import * as m from "@compozy/i18n/messages/transcript_messages";
import { useLocale } from "@compozy/i18n/react";
import { Button, ResizableDrawer } from "@compozy/ui";
import { ChevronDown, ChevronUp } from "@compozy/ui/icons";
import { useSelector } from "@xstate/store-react";
import { type RefObject, use, useRef, type ReactNode } from "react";

import { useAgentMessageIndex } from "@/components/assistant-ui/hooks/use-agent-message-index";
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
import type { AgentMessageMark } from "@/systems/session/lib/agent-message-types";
import { SessionTranscriptStatusContext } from "@/systems/session/lib/session-transcript-thread-context-value";

import {
  resolveActiveItemKey,
  resolveMarkNavigation,
  scrollTranscriptToMark,
  sectionTimeRange,
  useSessionMessagesDrawerBody,
  useSessionMessagesDrawerShell,
} from "./hooks/use-session-messages-drawer";

export interface SessionMessagesDrawerProps {
  agentName: string;
  sessionId: string;
  readOnly?: boolean;
  store: SessionWindowDrawerStore;
  openSession: SubagentNavigation["openSession"];
  children: ReactNode;
}

function SessionMessagesDrawerTitle({
  agentName,
  store,
}: {
  agentName: string;
  store: SessionWindowDrawerStore;
}) {
  const locale = useLocale();
  const index = useAgentMessageIndex();
  const target = useSelector(store, snapshot => snapshot.context.messages.target);
  const visibleKey = useSelector(store, snapshot => snapshot.context.messages.visibleKey);
  const activeItemKey = resolveActiveItemKey(index, target, visibleKey);
  const titleText = m.transcript_messages_agent_drawer_title({ agent: agentName }, { locale });
  const timeRange = sectionTimeRange(index, activeItemKey, locale);

  return (
    <span className="flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-0.5">
      <span className="truncate">{titleText}</span>
      {timeRange ? (
        <span className="shrink-0 text-transcript-meta font-normal text-subtle tabular-nums">
          {timeRange}
        </span>
      ) : null}
    </span>
  );
}

function SessionMessagesDrawerActions({
  store,
  hostRef,
}: {
  store: SessionWindowDrawerStore;
  hostRef: RefObject<HTMLDivElement | null>;
}) {
  const locale = useLocale();
  const index = useAgentMessageIndex();
  const target = useSelector(store, snapshot => snapshot.context.messages.target);
  const visibleKey = useSelector(store, snapshot => snapshot.context.messages.visibleKey);
  const activeItemKey = resolveActiveItemKey(index, target, visibleKey);
  const { previousMark, nextMark } = resolveMarkNavigation(index, activeItemKey);
  const previousLabel = m.transcript_messages_agent_previous_mark({}, { locale });
  const nextLabel = m.transcript_messages_agent_next_mark({}, { locale });
  const goToMark = (mark: AgentMessageMark | null) => {
    const itemKey = mark?.itemKeys[0];
    if (!mark || !itemKey) return;
    store.trigger.messagesShown({ itemKey, ring: false });
    scrollTranscriptToMark(hostRef.current, mark, store);
  };

  return (
    <>
      <Button
        type="button"
        aria-label={previousLabel}
        title={previousLabel}
        disabled={previousMark === null}
        onClick={() => goToMark(previousMark)}
        size="icon-sm"
        variant="quiet"
      >
        <ChevronUp aria-hidden="true" />
      </Button>
      <Button
        type="button"
        aria-label={nextLabel}
        title={nextLabel}
        disabled={nextMark === null}
        onClick={() => goToMark(nextMark)}
        size="icon-sm"
        variant="quiet"
      >
        <ChevronDown aria-hidden="true" />
      </Button>
    </>
  );
}

function SessionMessagesDrawerBody({
  agentName,
  store,
  openSession,
}: {
  agentName: string;
  store: SessionWindowDrawerStore;
  openSession: SubagentNavigation["openSession"];
}) {
  const body = useSessionMessagesDrawerBody({ store, openSession });
  if (!body.target) return null;
  return (
    <div
      className="flex min-h-0 flex-1 flex-col overflow-hidden"
      data-testid="session-messages-drawer"
    >
      <SubagentNavigationContext value={body.navigation}>
        <AgentMessageList
          index={body.index}
          sourcesById={body.sourcesById}
          agentName={agentName}
          target={body.target}
          older={body.older}
          onTarget={body.onTarget}
          onView={body.onView}
        />
      </SubagentNavigationContext>
    </div>
  );
}

function SessionMessagesDrawerHost({
  agentName,
  sessionId,
  readOnly,
  store,
  openSession,
  children,
}: Required<Pick<SessionMessagesDrawerProps, "readOnly">> & SessionMessagesDrawerProps) {
  const hostRef = useRef<HTMLDivElement>(null);
  const drawer = useSessionMessagesDrawerShell({ sessionId, readOnly, store, hostRef });

  return (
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
      initialFocus={drawer.initialFocus}
      returnFocus={drawer.returnFocus}
      title={
        drawer.open ? <SessionMessagesDrawerTitle agentName={agentName} store={store} /> : null
      }
      actions={
        drawer.open ? <SessionMessagesDrawerActions store={store} hostRef={hostRef} /> : null
      }
      content={
        drawer.open ? (
          <SessionMessagesDrawerBody
            agentName={agentName}
            store={store}
            openSession={openSession}
          />
        ) : null
      }
    >
      <div className="contents" ref={hostRef}>
        {children}
      </div>
    </ResizableDrawer>
  );
}

function SessionQuestionsAgentMessageIndexProvider({ children }: { children: ReactNode }) {
  const index = useAgentMessageIndex();
  return <AgentMessageIndexContext value={index}>{children}</AgentMessageIndexContext>;
}

/**
 * Provides `AgentMessageIndexContext` only while the Questions panel is mounted in a writable
 * session with a transcript, keeping closed windows unsubscribed from live message deltas.
 */
export function SessionQuestionsAgentMessagesProvider({ children }: { children: ReactNode }) {
  const drawer = use(AgentMessagesDrawerContext);
  const hasTranscript = use(SessionTranscriptStatusContext) !== undefined;
  if (!drawer || !hasTranscript) return children;
  return (
    <SessionQuestionsAgentMessageIndexProvider>
      {children}
    </SessionQuestionsAgentMessageIndexProvider>
  );
}

/**
 * The agent messages drawer of a session window (`_uiux.md` S2): shares the window's single
 * drawer store with the subagent drawer and side chat, provides `AgentMessagesDrawerContext`
 * around writable windows without remounting on read-only changes, and subscribes to transcript
 * messages only while the drawer is open.
 */
export function SessionMessagesDrawer({
  agentName,
  children,
  openSession,
  readOnly = false,
  sessionId,
  store,
}: SessionMessagesDrawerProps) {
  const hasTranscript = use(SessionTranscriptStatusContext) !== undefined;
  return (
    <AgentMessagesDrawerContext value={readOnly ? null : store}>
      {hasTranscript ? (
        <SessionMessagesDrawerHost
          agentName={agentName}
          openSession={openSession}
          readOnly={readOnly}
          sessionId={sessionId}
          store={store}
        >
          {children}
        </SessionMessagesDrawerHost>
      ) : (
        children
      )}
    </AgentMessagesDrawerContext>
  );
}
