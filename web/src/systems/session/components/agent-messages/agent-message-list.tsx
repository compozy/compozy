import type { ThreadMessage } from "@assistant-ui/react";
import * as mt from "@compozy/i18n/messages/transcript";
import * as m from "@compozy/i18n/messages/transcript_messages";
import { useLocale } from "@compozy/i18n/react";
import { Fragment, type ReactNode } from "react";

import { Button } from "@compozy/ui";

import { SessionLoadOlderButton } from "@/systems/session/components/session-load-older-button";
import { useSessionMessageOpen } from "@/systems/session/components/session-messages/use-session-message-open";
import type { MessagesDrawerTarget } from "@/systems/session/contexts/session-window-drawer-store";
import {
  indexMessagesById,
  resolveAgentMessageContent,
  resolveAgentMomentContent,
} from "@/systems/session/lib/agent-message-content";
import type { AgentMessageIndex } from "@/systems/session/lib/agent-message-types";
import { sessionMessageReplyIndex } from "@/systems/session/lib/session-message-replies";
import { steerProvenanceForMessages } from "@/systems/session/lib/steer-provenance-cache";

import { AgentMessageBubble } from "./agent-message-bubble";
import { AgentMessageMoment } from "./agent-message-moment";
import { buildAgentMessageDrawerRows } from "./agent-message-rows";
import { useAgentMessageList } from "./hooks/use-agent-message-list";
import { useAgentMessageSelf } from "./hooks/use-agent-message-peer";

export interface AgentMessageListProps {
  index: AgentMessageIndex;
  messages: readonly ThreadMessage[];
  /** The agent name of this session. */
  agentName: string;
  target: MessagesDrawerTarget;
  older: { available: boolean; loading: boolean; error: Error | null; onLoad: () => void };
  /** A press on a quote. */
  onTarget: (target: MessagesDrawerTarget) => void;
  /** The item in the middle of the screen changed. */
  onView: (itemKey: string) => void;
}

function AgentMessageOlderRow({
  loading,
  error,
  onLoad,
}: {
  loading: boolean;
  error: Error | null;
  onLoad: () => void;
}) {
  const locale = useLocale();
  if (error) {
    return (
      <div
        data-testid="agent-messages-older-error"
        className="flex items-center justify-center gap-2 px-5 py-2 text-transcript-meta text-destructive"
      >
        <span>
          {error.message || m.transcript_messages_agent_could_not_load_older({}, { locale })}
        </span>
        <Button type="button" variant="neutral" size="xs" onClick={onLoad}>
          {mt.transcript_try_again({}, { locale })}
        </Button>
      </div>
    );
  }
  return <SessionLoadOlderButton isLoading={loading} onClick={onLoad} />;
}

/**
 * Virtualized chronological conversation inside the messages drawer: sticky moments from the main
 * conversation, neutral agent message bubbles, older-history loading, find highlights and follow.
 */
export function AgentMessageList({
  index,
  messages,
  agentName,
  target,
  older,
  onTarget,
  onView,
}: AgentMessageListProps): ReactNode {
  const locale = useLocale();
  const self = useAgentMessageSelf(agentName);
  const onOpen = useSessionMessageOpen();

  const showOlder = older.available || older.loading || older.error !== null;
  const rows = buildAgentMessageDrawerRows(index, showOlder);
  const messagesById = indexMessagesById(messages);
  const replyIndex = sessionMessageReplyIndex(messages);
  const steerProvenance = steerProvenanceForMessages(messages, locale);

  const {
    viewportRef,
    contentRef,
    virtualItems,
    virtualTotalSize,
    measureVirtualElement,
    handleScroll,
    handleLoadOlder,
  } = useAgentMessageList({
    rows,
    target,
    onView,
    onLoadOlder: older.onLoad,
  });

  const paddingTop = virtualItems[0]?.start ?? 0;
  const paddingBottom = Math.max(0, virtualTotalSize - (virtualItems.at(-1)?.end ?? 0));

  return (
    <div
      ref={viewportRef}
      data-testid="agent-message-list"
      onScroll={handleScroll}
      className="h-full min-h-0 flex-1 overflow-y-auto pb-6"
    >
      <div ref={contentRef} className="w-full" style={{ paddingTop, paddingBottom }}>
        {virtualItems.map((virtualItem, itemIndex) => {
          const row = rows[virtualItem.index];
          if (!row) return null;

          const previousItem = itemIndex > 0 ? virtualItems[itemIndex - 1] : undefined;
          const gap =
            previousItem && virtualItem.index > previousItem.index + 1
              ? Math.max(0, virtualItem.start - previousItem.end)
              : 0;
          const spacer =
            gap > 0 ? (
              <div
                aria-hidden="true"
                data-testid="agent-message-virtual-gap"
                className="w-full"
                style={{ height: gap }}
              />
            ) : null;

          if (row.kind === "older") {
            return (
              <Fragment key={virtualItem.key}>
                {spacer}
                <div ref={measureVirtualElement} data-index={virtualItem.index} className="w-full">
                  <AgentMessageOlderRow
                    loading={older.loading}
                    error={older.error}
                    onLoad={handleLoadOlder}
                  />
                </div>
              </Fragment>
            );
          }

          if (row.kind === "moment") {
            const momentContent = resolveAgentMomentContent(row.moment, messagesById);
            return (
              <Fragment key={virtualItem.key}>
                {spacer}
                <div
                  ref={measureVirtualElement}
                  data-index={virtualItem.index}
                  className="sticky top-0 z-10 w-full"
                >
                  <AgentMessageMoment
                    writer={row.moment.writer}
                    agentLabel={self.label}
                    text={momentContent.text}
                    timestampMs={momentContent.timestampMs}
                  />
                </div>
              </Fragment>
            );
          }

          const content = resolveAgentMessageContent(
            row.item,
            messagesById,
            replyIndex,
            steerProvenance
          );
          const quotePreview = row.quote
            ? resolveAgentMessageContent(row.quote.item, messagesById, replyIndex, steerProvenance)
                .plainText
            : "";

          return (
            <Fragment key={virtualItem.key}>
              {spacer}
              <div ref={measureVirtualElement} data-index={virtualItem.index} className="w-full">
                <AgentMessageBubble
                  item={row.item}
                  content={content}
                  self={self}
                  quote={row.quote}
                  quotePreview={quotePreview}
                  continues={row.continues}
                  rung={target.itemKey === row.item.key && target.ring}
                  onTarget={onTarget}
                  onOpen={onOpen}
                />
              </div>
            </Fragment>
          );
        })}
      </div>
    </div>
  );
}
