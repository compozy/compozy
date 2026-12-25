// What the loaded transcript says about its session messages: which reply ended a watch, which
// message draws a call's "Sent to" card, and which message answers which (#760). An explicit
// answer names the message it answers (`in_reply_to`). The index correlates both ends inside one
// loaded transcript, from the daemon's typed facts only:
// - the sender's side holds the "Sent to" part whose `message_id` was answered;
// - the target's side holds the received prompt, whose rendered id can have a
//   suffix when another message reused its authored id.
// Message ids are chosen per send, so the same id may go to several targets:
// sent cards and answers are keyed by the peer session plus the message id.

import { shallowEqual } from "@xstate/store";

import {
  SESSION_MESSAGE_PART_NAME,
  sessionMessageMetadata,
  sessionMessageOrigin,
  sessionPromptMessageText,
  sessionReplyMeta,
  sessionSendKey,
  sessionSentMessagePart,
  type SessionReplyOutcome,
} from "./session-message-payload";
import { createThreadStableValue, sameEntries } from "./thread-stable-value";
import { isRecord, partTurnId, stringField } from "./timeline-message-parts";

interface ReplyIndexMessage {
  id?: string;
  role?: string;
  content?: unknown;
  metadata?: unknown;
}

/** Which message draws a call's "Sent to" card, and the message the call sent. */
export interface SessionSentCardOwner {
  messageId: string;
  /** The sent message from the call's arguments in any message that holds them; `""` when none does. */
  text: string;
}

export interface SessionMessageReplyIndex {
  /** How the reply to each watch ended, by watch id. */
  outcomes: ReadonlyMap<string, SessionReplyOutcome>;
  /**
   * Each call's "Sent to" card owner, by `sessionSendKey`. A call whose events straddle a
   * transcript split (a queued prompt recorded mid-call) leaves a part in both messages; the later
   * one carries the result, so it alone draws the card, reading the arguments from whichever
   * message holds them.
   */
  owners: ReadonlyMap<string, SessionSentCardOwner>;
  /** The thread message holding the "Sent to" card, by `sessionReplyKey(target, messageId)`. */
  sentByMessageId: ReadonlyMap<string, string>;
  /** `sessionReplyKey(answering session, messageId)` for every answer in this transcript. */
  answered: ReadonlySet<string>;
  /** Rendered id of a prompt received from that peer, keyed by its authored id. */
  receivedByMessageId: ReadonlyMap<string, string>;
}

/** The key that pairs one sent message with its answers: the peer session and the message id. */
export function sessionReplyKey(peerSessionId: string, messageId: string): string {
  return `${peerSessionId}\u0000${messageId}`;
}

/** What one message adds to the index. Most messages add nothing and share `NO_FACTS`. */
interface MessageFacts {
  reply: { watchId: string; outcome: SessionReplyOutcome } | null;
  /** The "Sent to" parts in this message, by `sessionSendKey`. */
  sendKeys: readonly string[];
  /** The same keys with the text from the arguments of the calls in this message. */
  texts: readonly (readonly [sendKey: string, text: string])[];
  /** Reply keys of the messages that this session sent from here. */
  sentKeys: readonly string[];
  /** Reply key of the prompt a peer sent, and of the message it answers. */
  received: { key: string; answers: string | null } | null;
}

const NO_FACTS: MessageFacts = {
  reply: null,
  sendKeys: [],
  texts: [],
  sentKeys: [],
  received: null,
};
// A stream delta replaces the live message only, so every other message keeps its facts.
const factsByMessage = new WeakMap<object, MessageFacts>();

function partName(part: Record<string, unknown>): string | null {
  const type = stringField(part, "type");
  if (type === "data") {
    const name = stringField(part, "name");
    return name ? `data-${name}` : null;
  }
  return type?.startsWith("data-") ? type : null;
}

function sendFacts(
  message: ReplyIndexMessage
): Pick<MessageFacts, "sendKeys" | "texts" | "sentKeys"> {
  const sendKeys: string[] = [];
  const texts: [string, string][] = [];
  const sentKeys: string[] = [];
  const content = typeof message.id === "string" ? message.content : null;
  for (const part of Array.isArray(content) ? content : []) {
    if (!isRecord(part)) continue;
    if (part.type === "tool-call") {
      const toolCallId = stringField(part, "toolCallId");
      const text = sessionPromptMessageText(part.args);
      if (toolCallId && text !== "")
        texts.push([sessionSendKey(partTurnId(part, message.id), toolCallId), text]);
      continue;
    }
    if (partName(part) !== SESSION_MESSAGE_PART_NAME) continue;
    const sent = sessionSentMessagePart(SESSION_MESSAGE_PART_NAME, part.data);
    if (!sent) continue;
    if (sent.toolCallId !== "")
      sendKeys.push(sessionSendKey(partTurnId(part, message.id), sent.toolCallId));
    if (message.role === "assistant" && sent.messageId)
      sentKeys.push(sessionReplyKey(sent.targetSessionId, sent.messageId));
  }
  return { sendKeys, texts, sentKeys };
}

function receivedFacts(message: ReplyIndexMessage): MessageFacts["received"] {
  const origin = message.role === "user" ? sessionMessageOrigin(message.metadata) : null;
  if (!origin || typeof message.id !== "string") return null;
  const custom = sessionMessageMetadata(message.metadata);
  const authoredId = custom ? stringField(custom, "message_id")?.trim() : undefined;
  return {
    key: sessionReplyKey(origin.sessionId, authoredId || message.id),
    answers: origin.inReplyTo ? sessionReplyKey(origin.sessionId, origin.inReplyTo) : null,
  };
}

function messageFacts(message: ReplyIndexMessage): MessageFacts {
  const cached = factsByMessage.get(message);
  if (cached) return cached;
  const reply = sessionReplyMeta(message.metadata);
  const received = receivedFacts(message);
  const { sendKeys, texts, sentKeys } = sendFacts(message);
  const empty = !reply && !received && sendKeys.length + texts.length + sentKeys.length === 0;
  const facts = empty ? NO_FACTS : { reply, sendKeys, texts, sentKeys, received };
  factsByMessage.set(message, facts);
  return facts;
}

const indexes = new WeakMap<object, SessionMessageReplyIndex>();
// Each "Sent to" card reads the index, so a delta to another message must keep its identity.
const stableIndex = createThreadStableValue<SessionMessageReplyIndex>(
  (held, next) =>
    sameEntries(held.outcomes, next.outcomes) &&
    sameEntries(held.owners, next.owners, shallowEqual) &&
    sameEntries(held.sentByMessageId, next.sentByMessageId) &&
    sameEntries(held.receivedByMessageId, next.receivedByMessageId) &&
    held.answered.size === next.answered.size &&
    [...next.answered].every(key => held.answered.has(key))
);

/** The index over the loaded messages. Its identity holds while no session message changes. */
export function sessionMessageReplyIndex(
  messages: readonly ReplyIndexMessage[]
): SessionMessageReplyIndex {
  const cached = indexes.get(messages);
  if (cached) return cached;
  const outcomes = new Map<string, SessionReplyOutcome>();
  const texts = new Map<string, string>();
  const drawnBy = new Map<string, string>();
  const sentByMessageId = new Map<string, string>();
  const answered = new Set<string>();
  const receivedByMessageId = new Map<string, string>();
  for (const message of messages) {
    const facts = messageFacts(message);
    if (facts === NO_FACTS) continue;
    const messageId = message.id ?? "";
    if (facts.reply) outcomes.set(facts.reply.watchId, facts.reply.outcome);
    for (const [key, text] of facts.texts) texts.set(key, text);
    for (const key of facts.sendKeys) drawnBy.set(key, messageId);
    for (const key of facts.sentKeys) sentByMessageId.set(key, messageId);
    if (!facts.received) continue;
    receivedByMessageId.set(facts.received.key, messageId);
    if (facts.received.answers) answered.add(facts.received.answers);
  }
  const owners = new Map<string, SessionSentCardOwner>();
  for (const [key, messageId] of drawnBy) {
    owners.set(key, { messageId, text: texts.get(key) ?? "" });
  }
  const index = stableIndex(messages, {
    outcomes,
    owners,
    sentByMessageId,
    answered,
    receivedByMessageId,
  });
  indexes.set(messages, index);
  return index;
}

/**
 * The thread message holding the message `inReplyTo` names: this session's
 * "Sent to" card for `peerSessionId`, or the received prompt itself. `null`
 * when it is not loaded.
 */
export function sessionReplyTargetMessageId(
  index: SessionMessageReplyIndex,
  inReplyTo: string | null | undefined,
  peerSessionId: string,
  replyDirection: "incoming" | "outgoing"
): string | null {
  if (!inReplyTo) return null;
  const originals =
    replyDirection === "incoming" ? index.sentByMessageId : index.receivedByMessageId;
  return originals.get(sessionReplyKey(peerSessionId, inReplyTo)) ?? null;
}
