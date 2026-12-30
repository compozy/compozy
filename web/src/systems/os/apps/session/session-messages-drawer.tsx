import * as m from "@compozy/i18n/messages/transcript_messages";
import { useLocale } from "@compozy/i18n/react";
import { Button, ResizableDrawer } from "@compozy/ui";
import { ChevronDown, ChevronUp } from "@compozy/ui/icons";
import { createAtom, type Atom } from "@xstate/store";
import { useSelector } from "@xstate/store-react";
import {
  memo,
  type RefObject,
  use,
  useLayoutEffect,
  useRef,
  useState,
  type ReactNode,
} from "react";

import { useAgentMessageIndex } from "@/components/assistant-ui/hooks/use-agent-message-index";
import { useAgentIdentityView } from "@/systems/agent";
import { AgentMessageList } from "@/systems/session/components/agent-messages/agent-message-list";
import type { AgentMessageListReadingPosition } from "@/systems/session/components/agent-messages/hooks/agent-message-list-reading";
import {
  AgentMessageIndexContext,
  AgentMessagesDrawerContext,
} from "@/systems/session/contexts/agent-messages-context-value";
import {
  SubagentNavigationContext,
  type SubagentNavigation,
} from "@/systems/session/contexts/session-subagents-context-value";
import type { SessionWindowDrawerStore } from "@/systems/session/contexts/session-window-drawer-store";
import {
  DisclosureOwnerContext,
  TranscriptDisclosuresContext,
} from "@/systems/session/contexts/transcript-disclosures-context-value";
import { EMPTY_AGENT_MESSAGE_INDEX } from "@/systems/session/lib/agent-message-index";
import type {
  AgentMessageIndex,
  AgentMessageMark,
} from "@/systems/session/lib/agent-message-types";
import { SessionTranscriptStatusContext } from "@/systems/session/lib/session-transcript-thread-context-value";

import {
  MESSAGES_DRAWER_INLINE_BREAKPOINT,
  MESSAGES_DRAWER_MAX_WIDTH,
  MESSAGES_DRAWER_MIN_WIDTH,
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

const SessionMessagesDrawerTitle = memo(function SessionMessagesDrawerTitle({
  agentName,
  store,
  indexAtom,
}: {
  agentName: string;
  store: SessionWindowDrawerStore;
  indexAtom: Atom<AgentMessageIndex>;
}) {
  const locale = useLocale();
  const identity = useAgentIdentityView(agentName);
  const index = useSelector(indexAtom, current => current);
  const targetItemKey = useSelector(
    store,
    snapshot => snapshot.context.messages.target?.itemKey ?? null
  );
  const visibleKey = useSelector(store, snapshot => snapshot.context.messages.visibleKey);
  const activeItemKey = resolveActiveItemKey(index, targetItemKey, visibleKey);
  const agentLabel = identity.label || agentName;
  const titleText = m.transcript_messages_agent_drawer_title({ agent: agentLabel }, { locale });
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
});

const SessionMessagesDrawerActions = memo(function SessionMessagesDrawerActions({
  store,
  indexAtom,
  hostRef,
}: {
  store: SessionWindowDrawerStore;
  indexAtom: Atom<AgentMessageIndex>;
  hostRef: RefObject<HTMLDivElement | null>;
}) {
  const locale = useLocale();
  const index = useSelector(indexAtom, current => current);
  const targetItemKey = useSelector(
    store,
    snapshot => snapshot.context.messages.target?.itemKey ?? null
  );
  const visibleKey = useSelector(store, snapshot => snapshot.context.messages.visibleKey);
  const activeItemKey = resolveActiveItemKey(index, targetItemKey, visibleKey);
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
});

function SessionMessagesDrawerBody({
  agentName,
  store,
  indexAtom,
  openSession,
  readingPositionRef,
}: {
  agentName: string;
  store: SessionWindowDrawerStore;
  indexAtom: Atom<AgentMessageIndex>;
  openSession: SubagentNavigation["openSession"];
  readingPositionRef: RefObject<AgentMessageListReadingPosition | null>;
}) {
  const body = useSessionMessagesDrawerBody({ store, openSession });

  // Publish only the stable `AgentMessageIndex` object to the header/actions so live text deltas
  // that keep index identity wake neither title nor mark navigation buttons (AM-15).
  useLayoutEffect(() => {
    if (indexAtom.get() !== body.index) indexAtom.set(body.index);
  }, [body.index, indexAtom]);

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
          replyIndex={body.replyIndex}
          steerProvenance={body.steerProvenance}
          agentName={agentName}
          target={body.target}
          older={body.older}
          onTarget={body.onTarget}
          onView={body.onView}
          readingPositionRef={readingPositionRef}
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
  const [indexAtom] = useState(() => createAtom<AgentMessageIndex>(EMPTY_AGENT_MESSAGE_INDEX));
  const drawer = useSessionMessagesDrawerShell({ sessionId, readOnly, store, hostRef });

  // The host releases the index, never a body: after a resize the old sheet body unmounts while
  // the inline body is already open on the same atom.
  useLayoutEffect(() => {
    if (!drawer.open) indexAtom.set(EMPTY_AGENT_MESSAGE_INDEX);
  }, [drawer.open, indexAtom]);

  return (
    <ResizableDrawer
      open={drawer.open}
      onOpenChange={drawer.onOpenChange}
      width={drawer.width}
      onWidthChange={drawer.onWidthChange}
      minWidth={MESSAGES_DRAWER_MIN_WIDTH}
      maxWidth={MESSAGES_DRAWER_MAX_WIDTH}
      inlineBreakpoint={MESSAGES_DRAWER_INLINE_BREAKPOINT}
      breakpointBasis="container"
      modal={false}
      initialFocus={drawer.initialFocus}
      returnFocus={drawer.returnFocus}
      title={
        drawer.open ? (
          <SessionMessagesDrawerTitle agentName={agentName} store={store} indexAtom={indexAtom} />
        ) : null
      }
      actions={
        drawer.open ? (
          <SessionMessagesDrawerActions store={store} indexAtom={indexAtom} hostRef={hostRef} />
        ) : null
      }
      content={
        drawer.open ? (
          <TranscriptDisclosuresContext value={drawer.disclosures}>
            <DisclosureOwnerContext value={`messages-drawer/${sessionId}`}>
              <SessionMessagesDrawerBody
                agentName={agentName}
                store={store}
                indexAtom={indexAtom}
                openSession={openSession}
                readingPositionRef={drawer.readingPositionRef}
              />
            </DisclosureOwnerContext>
          </TranscriptDisclosuresContext>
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
