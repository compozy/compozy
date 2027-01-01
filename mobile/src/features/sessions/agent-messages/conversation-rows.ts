import {
  buildAgentMessageDrawerRows,
  indexMessagesById,
  resolveAgentMessageContent,
  resolveAgentMomentContent,
  type AgentMessageContent,
  type AgentMessageDrawerRow,
  type AgentMessageItem,
  type AgentMessageSourceMessage,
} from "@compozy/client-core/transcript";
import type { Locale } from "@compozy/i18n";

import type { TranscriptMessage } from "@/data/sessions";

import type { AgentMessages } from "../transcript/agent-messages";
import type { TranscriptAttachment } from "../transcript/transcript-rows";
import { attachmentsOf } from "../transcript/user-rows";

/** A message that another one answers, or the last words of the other side before it. */
export interface ConversationQuote {
  kind: "question" | "context";
  item: AgentMessageItem;
  text: string;
}

export type ConversationRow =
  | { kind: "older"; key: string }
  /** A line of the main conversation, so the reader knows what happened there. */
  | {
      kind: "moment";
      key: string;
      writer: "operator" | "agent";
      text: string;
      at: number | null;
    }
  | {
      kind: "message";
      key: string;
      item: AgentMessageItem;
      /** Without the source message, so an equal row draws nothing again. */
      content: AgentMessageContent;
      attachments: readonly TranscriptAttachment[];
      quote: ConversationQuote | null;
      /** The same writer wrote the message above a moment before. */
      continues: boolean;
    };

/** The rows of the conversation. Each text is read when its row shows. */
export interface Conversation {
  rows: readonly AgentMessageDrawerRow[];
  /** What a row shows. */
  read(row: AgentMessageDrawerRow, locale: Locale): ConversationRow;
}

export function conversationOf(
  { index, sources, replies, steers }: AgentMessages,
  messages: readonly TranscriptMessage[],
  showOlder: boolean
): Conversation {
  const byId: ReadonlyMap<string, AgentMessageSourceMessage> = indexMessagesById(sources);
  const contentOf = (item: AgentMessageItem) =>
    resolveAgentMessageContent(item, byId, replies, steers, index.textByRow);
  const filesOf = (
    { source }: AgentMessageItem,
    { sourceMessage }: AgentMessageContent,
    locale: Locale
  ) => {
    const message =
      source === "received" && messages.find(candidate => candidate.id === sourceMessage?.id);
    return message ? attachmentsOf(message, locale) : [];
  };
  return {
    rows: buildAgentMessageDrawerRows(index, showOlder),
    read(row, locale) {
      if (row.kind === "older") return { kind: "older", key: row.key };
      if (row.kind === "moment") {
        const { text, timestampMs } = resolveAgentMomentContent(row.moment, byId, index.textByRow);
        return { kind: "moment", key: row.key, writer: row.moment.writer, text, at: timestampMs };
      }
      const { item, quote, continues, key } = row;
      const content = contentOf(item);
      return {
        kind: "message",
        key,
        item,
        content: { ...content, sourceMessage: null },
        attachments: filesOf(item, content, locale),
        quote: quote && { ...quote, text: contentOf(quote.item).plainText },
        continues,
      };
    },
  };
}
