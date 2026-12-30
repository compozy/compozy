// Pure index over the loaded transcript messages for marks in the transcript and items in the
// messages drawer (spec: "Agent messages beside the conversation", R1–R14, Safety Invariants 1–4).
// The transcript and the drawer read the same index, so they cannot disagree.
//
// Row classes (supplied by `options.rowsOf` from the transcript's own row derivation):
// - `message`: received session message, sent session message, reply wake, session steer receipt.
// - `own-text`: non-empty assistant prose (its last one carries `sent_replies` as an `answer` item).
// - `ends-mark`: operator prompt, question (clarify), permission, report, compaction, error, MCP
//   reload, unverified file mutation, non-reply wake, extension message, component card.
// - `neutral`: tool work, reasoning, live tool, turn fold, subagent card, empty/status rows.
//
// Item keys:
// - Received message and its steer receipt: `in:<sessionReplyKey(origin, authoredId)>` (identical).
// - Sent message: `sessionSendKey(turnId, toolCallId)`.
// - Reply wake: `reply:<message.id>`.
// - Answer (`sent_replies`): `answer:<message.id>`.
// When a key is already in use, the thread message ID is appended.

import { getLocale } from "@compozy/i18n";

import {
  hasIdenticalPrefix,
  isPlainAssistantTailDelta,
  sameAgentMessageIndex,
} from "./agent-message-equality";
import {
  messageIndexFacts,
  peerFromOrigin,
  peerFromRecipient,
  peerFromReply,
  peerFromSent,
  type MessageIndexFacts,
} from "./agent-message-facts";
import {
  isSessionSteerSender,
  remoteTargetsByWatch,
  resolveAgentMessageLinks,
  scopedWatchKey,
  type PendingAgentMessageItem,
} from "./agent-message-links";
import {
  parseTranscriptRowKey,
  transcriptRowKey,
  type AgentMessageIndex,
  type AgentMessageIndexOptions,
  type AgentMessageItem,
  type AgentMessageMark,
  type AgentMessageMoment,
  type AgentMessagePeer,
  type AgentMessageRow,
  type AgentMessageSourceMessage,
  type AgentMessageVerb,
  type TranscriptRowKey,
} from "./agent-message-types";
import {
  sessionMessageReplyIndex,
  sessionReplyKey,
  sessionSentPeer,
} from "./session-message-replies";
import { replyRecipientKey, type ReplyRecipient } from "./session-sent-replies";
import { deriveTurnOutcomes } from "./session-turn-outcomes";
import { steerProvenanceForMessages } from "./steer-provenance-cache";
import { createThreadStableValue } from "./thread-stable-value";

export { agentMessageSourcesById } from "./agent-message-equality";
export { contextOf, itemOfRow, talkOfTurn } from "./agent-message-queries";
export { parseTranscriptRowKey, transcriptRowKey } from "./agent-message-types";
export type {
  AgentMessageIndex,
  AgentMessageIndexOptions,
  AgentMessageItem,
  AgentMessageMark,
  AgentMessageMoment,
  AgentMessagePeer,
  AgentMessageRow,
  AgentMessageSection,
  AgentMessageSource,
  AgentMessageSourceMessage,
  AgentMessageSteerReceipt,
  AgentMessageSteerReceiptRef,
  AgentMessageVerb,
  ParsedTranscriptRowKey,
  TranscriptRowKey,
} from "./agent-message-types";

export const EMPTY_AGENT_MESSAGE_INDEX: AgentMessageIndex = {
  marks: [],
  sections: [],
  markByAnchor: new Map(),
  hidden: new Set(),
  markOfItem: new Map(),
  itemByKey: new Map(),
};

const stableIndex = createThreadStableValue<AgentMessageIndex>(sameAgentMessageIndex);

interface ThreadProjectionSnapshot {
  messages: readonly AgentMessageSourceMessage[];
  startLoaded: boolean;
  running: boolean;
  tailFacts: MessageIndexFacts;
  tailRows: readonly AgentMessageRow[];
  index: AgentMessageIndex;
}

const lastProjectionByThread = new WeakMap<object, ThreadProjectionSnapshot>();

function uniqueItemKey(baseKey: string, messageId: string, used: Set<string>): string {
  if (!used.has(baseKey)) {
    used.add(baseKey);
    return baseKey;
  }
  let candidate = `${baseKey}:${messageId}`;
  let suffix = 2;
  while (used.has(candidate)) {
    candidate = `${baseKey}:${messageId}:${suffix}`;
    suffix += 1;
  }
  used.add(candidate);
  return candidate;
}

function verbForMessage(inReplyTo: string | undefined, requestedReply: boolean): AgentMessageVerb {
  if (inReplyTo) return "answers";
  if (requestedReply) return "asks";
  return "tells";
}

function answerPeers(records: readonly ReplyRecipient[]): AgentMessagePeer[] {
  const seen = new Set<string>();
  const peers: AgentMessagePeer[] = [];
  for (const record of records) {
    const key = replyRecipientKey(record);
    if (seen.has(key)) continue;
    seen.add(key);
    peers.push(peerFromRecipient(record));
  }
  return peers;
}

function lastOwnTextRowIndex(rows: readonly AgentMessageRow[]): number {
  for (let index = rows.length - 1; index >= 0; index -= 1) {
    if (rows[index]!.class === "own-text") return index;
  }
  return -1;
}

/** Pure single-pass index over loaded transcript messages for marks and drawer sections. */
export function agentMessageIndex(
  messages: readonly AgentMessageSourceMessage[],
  options: AgentMessageIndexOptions
): AgentMessageIndex {
  if (messages.length === 0) return EMPTY_AGENT_MESSAGE_INDEX;

  const running = options.running === true;
  const firstMessage = messages[0]!;
  const prev = lastProjectionByThread.get(firstMessage);
  if (
    prev &&
    prev.startLoaded === options.startLoaded &&
    prev.running === running &&
    hasIdenticalPrefix(prev.messages, messages)
  ) {
    const prevTail = prev.messages[prev.messages.length - 1]!;
    const nextTail = messages[messages.length - 1]!;
    if (nextTail !== prevTail) {
      const nextTailFacts = messageIndexFacts(nextTail);
      const nextTailRows = options.rowsOf(nextTail);
      if (
        isPlainAssistantTailDelta(
          prevTail,
          nextTail,
          prev.tailFacts,
          nextTailFacts,
          prev.tailRows,
          nextTailRows
        )
      ) {
        prev.messages = messages;
        prev.tailFacts = nextTailFacts;
        prev.tailRows = nextTailRows;
        return prev.index;
      }
    }
  }

  const replyIndex = sessionMessageReplyIndex(messages);
  const steerIndex = steerProvenanceForMessages(messages, getLocale());
  const turnOutcomes = deriveTurnOutcomes(messages);
  const allFacts = messages.map(messageIndexFacts);
  const remoteTargets = remoteTargetsByWatch(allFacts);

  const usedKeys = new Set<string>();
  const pendingItems: PendingAgentMessageItem[] = [];
  const marks: { anchor: TranscriptRowKey; itemKeys: string[] }[] = [];
  const markByAnchor = new Map<TranscriptRowKey, AgentMessageMark>();
  const hidden = new Set<TranscriptRowKey>();
  const markOfItem = new Map<string, AgentMessageMark>();
  const itemByKey = new Map<string, AgentMessageItem>();
  const sections: { moment: AgentMessageMoment | null; items: AgentMessageItem[] }[] = [];
  let lastRows: readonly AgentMessageRow[] = [];

  let currentMark: { anchor: TranscriptRowKey; itemKeys: string[] } | null = null;
  let pendingMoment: AgentMessageMoment | null = null;
  let seenNonNeutralRow = false;

  const pushToSection = (item: AgentMessageItem) => {
    if (sections.length === 0 || pendingMoment !== null) {
      sections.push({ moment: pendingMoment, items: [item] });
      pendingMoment = null;
    } else {
      sections.at(-1)!.items.push(item);
    }
    itemByKey.set(item.key, item);
  };

  const addMarkedItem = (item: AgentMessageItem, rowKey: TranscriptRowKey) => {
    if (currentMark === null) {
      currentMark = { anchor: rowKey, itemKeys: [item.key] };
      marks.push(currentMark);
      markByAnchor.set(rowKey, currentMark);
    } else {
      currentMark.itemKeys.push(item.key);
      if (rowKey !== currentMark.anchor) hidden.add(rowKey);
    }
    markOfItem.set(item.key, currentMark);
  };

  const emitAnswer = (
    message: AgentMessageSourceMessage,
    messageIndex: number,
    facts: MessageIndexFacts,
    rowId: string | null
  ) => {
    const rowKey = transcriptRowKey(message.id, rowId);
    const key = uniqueItemKey(`answer:${message.id}`, message.id, usedKeys);
    const textMs = rowId !== null ? (facts.textTimestampByRowId.get(rowId) ?? null) : null;
    const item: AgentMessageItem = {
      key,
      source: "answer",
      direction: "out",
      verb: "answers",
      peers: answerPeers(facts.sentReplies),
      timestampMs: textMs ?? facts.timestampMs,
      row: rowKey,
      answers: [],
      wait: null,
      interim: facts.sentReplies.some(entry => entry.interim),
      held: false,
      send: null,
      receipt: null,
    };
    pushToSection(item);
    pendingItems.push({
      item,
      messageIndex,
      messageTurnId: facts.turnId,
      authoredId: facts.authoredId,
      answerRecords: facts.sentReplies,
    });
  };

  for (let messageIndex = 0; messageIndex < messages.length; messageIndex += 1) {
    const message = messages[messageIndex]!;
    const facts = allFacts[messageIndex]!;
    const rows = options.rowsOf(message);
    if (messageIndex === messages.length - 1) lastRows = rows;
    const hasAnswer = message.role === "assistant" && facts.sentReplies.length > 0;
    const answerRowIndex = hasAnswer ? lastOwnTextRowIndex(rows) : -1;

    for (let rowIndex = 0; rowIndex < rows.length; rowIndex += 1) {
      const row = rows[rowIndex]!;
      const rowKey = transcriptRowKey(message.id, row.rowId);

      if (row.class === "neutral") continue;

      if (row.class === "ends-mark") {
        currentMark = null;
        seenNonNeutralRow = true;
        if (row.rowId === null && facts.operator) {
          pendingMoment = { row: rowKey, writer: "operator" };
        }
        continue;
      }

      if (row.class === "own-text") {
        currentMark = null;
        seenNonNeutralRow = true;
        if (hasAnswer && rowIndex === answerRowIndex) {
          emitAnswer(message, messageIndex, facts, row.rowId);
        } else {
          pendingMoment = { row: rowKey, writer: "agent" };
        }
        continue;
      }

      if (row.rowId === null && facts.reply) {
        const key = uniqueItemKey(`reply:${message.id}`, message.id, usedKeys);
        const item: AgentMessageItem = {
          key,
          source: "reply",
          direction: "in",
          verb: "answers",
          peers: [peerFromReply(facts.reply)],
          timestampMs: facts.timestampMs,
          row: rowKey,
          answers: [],
          wait: facts.reply.outcome,
          interim: facts.reply.interim === true,
          held: false,
          send: null,
          receipt: null,
        };
        seenNonNeutralRow = true;
        pushToSection(item);
        addMarkedItem(item, rowKey);
        pendingItems.push({
          item,
          messageIndex,
          messageTurnId: facts.turnId,
          authoredId: facts.authoredId,
          reply: facts.reply,
        });
        continue;
      }

      if (row.rowId === null && facts.origin) {
        const isOpening = options.startLoaded && !seenNonNeutralRow;
        const baseKey = `in:${sessionReplyKey(facts.origin, facts.authoredId)}`;
        const key = uniqueItemKey(baseKey, message.id, usedKeys);
        const item: AgentMessageItem = {
          key,
          source: "received",
          direction: "in",
          verb: verbForMessage(
            facts.origin.inReplyTo,
            facts.origin.notifyOnComplete || facts.origin.replyWatchId !== null
          ),
          peers: [peerFromOrigin(facts.origin)],
          timestampMs: facts.timestampMs,
          row: rowKey,
          answers: [],
          wait: null,
          interim: false,
          held: false,
          send: null,
          receipt: null,
        };
        seenNonNeutralRow = true;
        pushToSection(item);
        if (!isOpening) addMarkedItem(item, rowKey);
        pendingItems.push({
          item,
          messageIndex,
          messageTurnId: facts.turnId,
          authoredId: facts.authoredId,
          origin: facts.origin,
        });
        continue;
      }

      if (row.rowId !== null) {
        const sentFact = facts.sentByRowId.get(row.rowId);
        if (sentFact) {
          const owner = sentFact.part.toolCallId
            ? replyIndex.owners.get(sentFact.sendKey)
            : undefined;
          if (owner !== undefined && owner.messageId !== message.id) continue;
          const remoteTarget = sentFact.part.replyWatchId
            ? remoteTargets.get(
                scopedWatchKey(sessionSentPeer(sentFact.part), sentFact.part.replyWatchId)
              )
            : undefined;
          const key = uniqueItemKey(sentFact.sendKey, message.id, usedKeys);
          const item: AgentMessageItem = {
            key,
            source: "sent",
            direction: "out",
            verb: verbForMessage(sentFact.part.inReplyTo, sentFact.requestedReply),
            peers: [peerFromSent(sentFact.part, remoteTarget)],
            timestampMs: sentFact.timestampMs ?? facts.timestampMs,
            row: rowKey,
            answers: [],
            wait: null,
            interim: false,
            held: false,
            send: sentFact.state,
            receipt: null,
          };
          seenNonNeutralRow = true;
          pushToSection(item);
          addMarkedItem(item, rowKey);
          pendingItems.push({
            item,
            messageIndex,
            messageTurnId: sentFact.turnId ?? facts.turnId,
            authoredId: sentFact.part.messageId ?? message.id,
            sent: sentFact,
          });
          continue;
        }

        const derivedReceipts =
          row.receipts ??
          (() => {
            const steerCluster = facts.steerByRowId.get(row.rowId);
            if (!steerCluster) return [];
            const fallbackPartId = row.rowId.startsWith("data:") ? row.rowId.slice(5) : row.rowId;
            return steerIndex
              .receiptsForCluster(steerCluster.firstData, steerCluster.count)
              .map(provenance => ({
                partId: fallbackPartId,
                timestampMs: steerCluster.timestampMs,
                turnId: steerCluster.turnId,
                provenance,
              }));
          })();
        for (const entry of derivedReceipts) {
          const receipt = entry.provenance;
          if (!isSessionSteerSender(receipt.sender)) continue;
          const origin = receipt.sender;
          const baseKey = `in:${sessionReplyKey(origin, receipt.messageId)}`;
          const key = uniqueItemKey(baseKey, message.id, usedKeys);
          const item: AgentMessageItem = {
            key,
            source: "steer",
            direction: "in",
            verb: verbForMessage(
              origin.inReplyTo,
              origin.notifyOnComplete || origin.replyWatchId !== null
            ),
            peers: [peerFromOrigin(origin)],
            timestampMs: entry.timestampMs ?? facts.timestampMs,
            row: rowKey,
            answers: [],
            wait: null,
            interim: false,
            held: false,
            send: null,
            receipt: { messageId: receipt.messageId || null, partId: entry.partId },
          };
          seenNonNeutralRow = true;
          pushToSection(item);
          addMarkedItem(item, rowKey);
          pendingItems.push({
            item,
            messageIndex,
            messageTurnId: entry.turnId ?? facts.turnId,
            authoredId: receipt.messageId,
            origin,
            steer: receipt,
          });
        }
      }
    }

    if (hasAnswer && answerRowIndex === -1) {
      currentMark = null;
      seenNonNeutralRow = true;
      emitAnswer(message, messageIndex, facts, null);
    }
  }

  resolveAgentMessageLinks(pendingItems, messages, allFacts, turnOutcomes, running);

  const result = stableIndex(messages, {
    marks,
    sections,
    markByAnchor,
    hidden,
    markOfItem,
    itemByKey,
  });
  lastProjectionByThread.set(firstMessage, {
    messages,
    startLoaded: options.startLoaded,
    running,
    tailFacts: allFacts[allFacts.length - 1]!,
    tailRows: lastRows,
    index: result,
  });
  return result;
}

const EMPTY_SOURCES_BY_ID: ReadonlyMap<string, AgentMessageSourceMessage> = new Map();

/**
 * Returns a map keyed by thread message ID for only the messages referenced by `index` (items and
 * moments). Preserves `previous` when every referenced message resolves to the same object.
 */
export function agentMessageSourcesById(
  messages: readonly AgentMessageSourceMessage[],
  index: AgentMessageIndex,
  previous?: ReadonlyMap<string, AgentMessageSourceMessage>
): ReadonlyMap<string, AgentMessageSourceMessage> {
  const needed = new Set<string>();
  for (const section of index.sections) {
    if (section.moment) {
      const parsed = parseTranscriptRowKey(section.moment.row);
      if (parsed) needed.add(parsed.messageId);
    }
    for (const item of section.items) {
      const parsed = parseTranscriptRowKey(item.row);
      if (parsed) needed.add(parsed.messageId);
    }
  }
  if (needed.size === 0) {
    return previous && previous.size === 0 ? previous : EMPTY_SOURCES_BY_ID;
  }
  const next = new Map<string, AgentMessageSourceMessage>();
  for (const message of messages) {
    if (message.id && needed.has(message.id)) {
      next.set(message.id, message);
    }
  }
  if (previous && previous.size === next.size) {
    let unchanged = true;
    for (const [id, message] of next) {
      if (previous.get(id) !== message) {
        unchanged = false;
        break;
      }
    }
    if (unchanged) return previous;
  }
  return next;
}
