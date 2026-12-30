import { type Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import { use } from "react";

import { useSessionRuntimeRenderContext } from "@/systems/session/hooks/use-session-runtime-render-context";
import {
  agentMessageIndex,
  EMPTY_AGENT_MESSAGE_INDEX,
  type AgentMessageIndex,
  type AgentMessageSourceMessage,
} from "@/systems/session/lib/agent-message-index";
import {
  SessionTranscriptHasOlderContext,
  SessionTranscriptMessagesContext,
} from "@/systems/session/lib/session-transcript-thread-context-value";
import { steerProvenanceForMessages } from "@/systems/session/lib/steer-provenance-cache";

import { createAgentMessageRows } from "../agent-message-rows";
import type { ExpiredInteractionsMap } from "../session-assistant-message.logic";

interface CachedThreadIndex {
  startLoaded: boolean;
  locale: Locale;
  expiredInteractions: ExpiredInteractionsMap | undefined;
  running: boolean;
  index: AgentMessageIndex;
}

const indexByMessages = new WeakMap<readonly AgentMessageSourceMessage[], CachedThreadIndex>();

function cachedAgentMessageIndex(
  messages: readonly AgentMessageSourceMessage[],
  startLoaded: boolean,
  locale: Locale,
  expiredInteractions: ExpiredInteractionsMap | undefined,
  running: boolean
): AgentMessageIndex {
  const cached = indexByMessages.get(messages);
  if (
    cached &&
    cached.startLoaded === startLoaded &&
    cached.locale === locale &&
    cached.expiredInteractions === expiredInteractions &&
    cached.running === running
  ) {
    return cached.index;
  }
  const provenance = steerProvenanceForMessages(messages, locale);
  const rowsOf = createAgentMessageRows(messages, { locale, provenance, expiredInteractions });
  const index = agentMessageIndex(messages, { startLoaded, rowsOf, running });
  indexByMessages.set(messages, { startLoaded, locale, expiredInteractions, running, index });
  return index;
}

/**
 * Pure read of the loaded transcript, cached by the message list. Two callers get the same object,
 * inside or outside a `SessionThread` (and outside `SteerProvenanceProvider`).
 */
export function useAgentMessageIndex(): AgentMessageIndex {
  const messages = use(SessionTranscriptMessagesContext);
  const hasOlder = use(SessionTranscriptHasOlderContext) ?? false;
  const renderContext = useSessionRuntimeRenderContext();
  const locale = useLocale();
  if (!messages || messages.length === 0) return EMPTY_AGENT_MESSAGE_INDEX;
  return cachedAgentMessageIndex(
    messages,
    !hasOlder,
    locale,
    renderContext?.expiredInteractions,
    renderContext?.sessionRunning === true
  );
}
