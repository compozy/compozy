import type { ThreadMessage } from "@assistant-ui/react";
import * as mt from "@compozy/i18n/messages/transcript";
import * as m from "@compozy/i18n/messages/transcript_messages";
import { useLocale } from "@compozy/i18n/react";
import { Fragment, memo, type ReactNode } from "react";

import { Button } from "@compozy/ui";

import { SessionLoadOlderButton } from "@/systems/session/components/session-load-older-button";
import type { SessionMessageOpen } from "@/systems/session/components/session-messages/session-message-party";
import { useSessionMessageOpen } from "@/systems/session/components/session-messages/use-session-message-open";
import type {
  MessagesDrawerTarget,
  MessagesDrawerTargetRequest,
} from "@/systems/session/contexts/session-window-drawer-store";
import {
  indexMessagesById,
  resolveAgentMessageContent,
  resolveAgentMomentContent,
} from "@/systems/session/lib/agent-message-content";
import type {
  AgentMessageIndex,
  AgentMessageSourceMessage,
} from "@/systems/session/lib/agent-message-types";
import {
  sessionMessageReplyIndex,
  type SessionMessageReplyIndex,
} from "@/systems/session/lib/session-message-replies";
import type { SteerProvenanceIndex } from "@/systems/session/lib/steer-provenance";
import { steerProvenanceForMessages } from "@/systems/session/lib/steer-provenance-cache";

import { AgentMessageBubble, type AgentMessageSelfInfo } from "./agent-message-bubble";
import { AgentMessageMoment } from "./agent-message-moment";
import { buildAgentMessageDrawerRows, type AgentMessageDrawerRow } from "./agent-message-rows";
import { useAgentMessageList } from "./hooks/use-agent-message-list";
import { useAgentMessageSelf } from "./hooks/use-agent-message-peer";

const EMPTY_MESSAGES: readonly AgentMessageSourceMessage[] = [];
const sourceListByMap = new WeakMap<
  ReadonlyMap<string, AgentMessageSourceMessage>,
  readonly AgentMessageSourceMessage[]
>();

function sourceListForMap(
  map: ReadonlyMap<string, AgentMessageSourceMessage>
): readonly AgentMessageSourceMessage[] {
  const cached = sourceListByMap.get(map);
  if (cached) return cached;
  const list = Array.from(map.values());
  sourceListByMap.set(map, list);
  return list;
}

export interface AgentMessageListProps {
  index: AgentMessageIndex;
  /**
   * Stable map of only the messages referenced by `index` (produced by `agentMessageSourcesById`).
   * Preferred over `messages` so unrelated live prose deltas never re-render the list.
   */
  sourcesById?: ReadonlyMap<string, AgentMessageSourceMessage>;
  /** Complete-thread reply index (AM-24); falls back to `sourceList` only for standalone callers. */
  replyIndex?: SessionMessageReplyIndex;
  /** Complete-thread steer provenance index (AM-24); falls back to `sourceList` only for standalone callers. */
  steerProvenance?: SteerProvenanceIndex;
  /** Fallback message array when `sourcesById` is not supplied (stories and standalone tests). */
  messages?: readonly ThreadMessage[];
  /** The agent name of this session. */
  agentName: string;
  target: MessagesDrawerTarget;
  older: { available: boolean; loading: boolean; error: Error | null; onLoad: () => void };
  /** A press on a quote. */
  onTarget: (target: MessagesDrawerTargetRequest) => void;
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

function AgentMessageVirtualRow({
  row,
  rowIndex,
  measureVirtualElement,
  older,
  onLoadOlder,
  self,
  messagesById,
  replyIndex,
  steerProvenance,
  target,
  onTarget,
  onOpen,
}: {
  row: AgentMessageDrawerRow;
  rowIndex: number;
  measureVirtualElement: (element: HTMLDivElement | null) => void;
  older: AgentMessageListProps["older"];
  onLoadOlder: () => void;
  self: AgentMessageSelfInfo;
  messagesById: ReadonlyMap<string, AgentMessageSourceMessage>;
  replyIndex: SessionMessageReplyIndex;
  steerProvenance: SteerProvenanceIndex;
  target: MessagesDrawerTarget;
  onTarget: (target: MessagesDrawerTargetRequest) => void;
  onOpen?: SessionMessageOpen;
}) {
  if (row.kind === "older") {
    return (
      <div ref={measureVirtualElement} data-index={rowIndex} className="w-full">
        <AgentMessageOlderRow loading={older.loading} error={older.error} onLoad={onLoadOlder} />
      </div>
    );
  }

  if (row.kind === "moment") {
    const momentContent = resolveAgentMomentContent(row.moment, messagesById);
    return (
      <div ref={measureVirtualElement} data-index={rowIndex} className="sticky top-0 z-10 w-full">
        <AgentMessageMoment
          writer={row.moment.writer}
          agentLabel={self.label}
          text={momentContent.text}
          timestampMs={momentContent.timestampMs}
        />
      </div>
    );
  }

  const content = resolveAgentMessageContent(row.item, messagesById, replyIndex, steerProvenance);
  const quotePreview = row.quote
    ? resolveAgentMessageContent(row.quote.item, messagesById, replyIndex, steerProvenance)
        .plainText
    : "";

  const revealForFind = target.itemKey === row.item.key && (target.needles?.length ?? 0) > 0;

  return (
    <div ref={measureVirtualElement} data-index={rowIndex} className="w-full">
      <AgentMessageBubble
        item={row.item}
        content={content}
        self={self}
        quote={row.quote}
        quotePreview={quotePreview}
        continues={row.continues}
        rung={target.itemKey === row.item.key && target.ring}
        revealForFind={revealForFind}
        onTarget={onTarget}
        onOpen={onOpen}
      />
    </div>
  );
}

/**
 * Virtualized chronological conversation inside the messages drawer: sticky moments from the main
 * conversation, neutral agent message bubbles, older-history loading, find highlights and follow.
 */
export const AgentMessageList = memo(function AgentMessageList({
  index,
  sourcesById,
  replyIndex: replyIndexProp,
  steerProvenance: steerProvenanceProp,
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
  const sourceList = sourcesById ? sourceListForMap(sourcesById) : (messages ?? EMPTY_MESSAGES);
  const messagesById = sourcesById ?? indexMessagesById(sourceList);
  const replyIndex = replyIndexProp ?? sessionMessageReplyIndex(sourceList);
  const steerProvenance = steerProvenanceProp ?? steerProvenanceForMessages(sourceList, locale);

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

          return (
            <Fragment key={virtualItem.key}>
              {gap > 0 ? (
                <div
                  aria-hidden="true"
                  data-testid="agent-message-virtual-gap"
                  className="w-full"
                  style={{ height: gap }}
                />
              ) : null}
              <AgentMessageVirtualRow
                row={row}
                rowIndex={virtualItem.index}
                measureVirtualElement={measureVirtualElement}
                older={older}
                onLoadOlder={handleLoadOlder}
                self={self}
                messagesById={messagesById}
                replyIndex={replyIndex}
                steerProvenance={steerProvenance}
                target={target}
                onTarget={onTarget}
                onOpen={onOpen}
              />
            </Fragment>
          );
        })}
      </div>
    </div>
  );
});
