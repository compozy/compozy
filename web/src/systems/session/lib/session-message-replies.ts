// What the loaded transcript says about its session messages: which reply ended a watch, which
// message draws a call's "Sent to" card, and which message answers which (#760). An explicit
// answer names the message it answers (`in_reply_to`). The index correlates both ends inside one
// loaded transcript, from the daemon's typed facts only:
// - the sender's side holds the "Sent to" part whose `message_id` was answered;
// - the target's side holds the received prompt, whose rendered id can have a
//   suffix when another message reused its authored id.
// Message ids are chosen per send, so the same id may go to several targets, and two computers can
// hold the same session id: sent cards and answers are keyed by the computer of the peer, its
// session and the message id. A session id is unique on its computer and stays when the session
// moves to another profile, so the profile is not part of the key.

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
  type SessionReplyMeta,
  type SessionSentMessagePart,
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

interface MessagePeer {
  workspaceId: string;
  sessionId: string;
}

export interface SessionMessageReplyIndex {
  /** Distinct label reads that belong to this loaded thread. */
  peers: ReadonlyMap<string, MessagePeer>;
  /** Remote identity for the original send, indexed by its watch. */
  remoteTargets: ReadonlyMap<string, SessionReplyMeta>;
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

/** The other session of an exchange, on its own computer. */
export interface SessionReplyPeer {
  sessionId: string;
  /** Absent on the computer of this transcript, and for a device. */
  computerId?: string;
  /** Names a device that has no computer ID. */
  computerName?: string;
}

/** The key that pairs one sent message with its answers: the peer and the message id. */
export function sessionReplyKey(peer: SessionReplyPeer, messageId: string): string {
  const device = peer.computerId ? "" : (peer.computerName ?? "");
  return JSON.stringify([peer.computerId ?? "", device, peer.sessionId, messageId]);
}

/**
 * The target of a send. An older record holds only the selector: it pairs with an answer when it is
 * the ID of the computer, and a name pairs with none.
 */
export function sessionSentPeer(sent: SessionSentMessagePart): SessionReplyPeer {
  const computerId = sent.targetComputerId ?? sent.targetComputer;
  return { sessionId: sent.targetSessionId, ...(computerId ? { computerId } : {}) };
}

/** The key of one label read in `peers`. */
export function messagePeerKey(peer: MessagePeer): string {
  return JSON.stringify([peer.workspaceId, peer.sessionId]);
}

/** What one message adds to the index. Most messages add nothing and share `NO_FACTS`. */
interface MessageFacts {
  peers: readonly MessagePeer[];
  reply: SessionReplyMeta | null;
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
  peers: [],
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
  message: ReplyIndexMessage,
  peers: MessagePeer[]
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
    const target = sessionSentPeer(sent);
    if (!target.computerId)
      peers.push({ sessionId: sent.targetSessionId, workspaceId: sent.targetWorkspaceId });
    if (sent.toolCallId !== "")
      sendKeys.push(sessionSendKey(partTurnId(part, message.id), sent.toolCallId));
    if (message.role === "assistant" && sent.messageId)
      sentKeys.push(sessionReplyKey(target, sent.messageId));
  }
  return { sendKeys, texts, sentKeys };
}

function receivedFacts(message: ReplyIndexMessage, peers: MessagePeer[]): MessageFacts["received"] {
  const origin = message.role === "user" ? sessionMessageOrigin(message.metadata) : null;
  if (!origin || typeof message.id !== "string") return null;
  if (!origin.computerId && !origin.computerName)
    peers.push({ sessionId: origin.sessionId, workspaceId: origin.workspaceId });
  const custom = sessionMessageMetadata(message.metadata);
  const authoredId = custom ? stringField(custom, "message_id")?.trim() : undefined;
  return {
    key: sessionReplyKey(origin, authoredId || message.id),
    answers: origin.inReplyTo ? sessionReplyKey(origin, origin.inReplyTo) : null,
  };
}

function messageFacts(message: ReplyIndexMessage): MessageFacts {
  const cached = factsByMessage.get(message);
  if (cached) return cached;
  const reply = sessionReplyMeta(message.metadata);
  const peers: MessagePeer[] = [];
  const received = receivedFacts(message, peers);
  const { sendKeys, texts, sentKeys } = sendFacts(message, peers);
  const synthetic = sessionMessageMetadata(message.metadata)?.synthetic;
  if (isRecord(synthetic)) {
    const sessionId = stringField(synthetic, "child_session_id")?.trim();
    if (sessionId && !reply?.computerId)
      peers.push({
        sessionId,
        workspaceId: stringField(synthetic, "child_workspace_id")?.trim() ?? "",
      });
  }
  const empty =
    peers.length === 0 &&
    !reply &&
    !received &&
    sendKeys.length + texts.length + sentKeys.length === 0;
  const facts = empty ? NO_FACTS : { peers, reply, sendKeys, texts, sentKeys, received };
  factsByMessage.set(message, facts);
  return facts;
}

const indexes = new WeakMap<object, SessionMessageReplyIndex>();
// Each "Sent to" card reads the index, so a delta to another message must keep its identity.
const stableIndex = createThreadStableValue<SessionMessageReplyIndex>(
  (held, next) =>
    sameEntries(held.peers, next.peers, shallowEqual) &&
    sameEntries(held.remoteTargets, next.remoteTargets, shallowEqual) &&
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
  const peers = new Map<string, MessagePeer>();
  const remoteTargets = new Map<string, SessionReplyMeta>();
  const outcomes = new Map<string, SessionReplyOutcome>();
  const texts = new Map<string, string>();
  const drawnBy = new Map<string, string>();
  const sentByMessageId = new Map<string, string>();
  const answered = new Set<string>();
  const receivedByMessageId = new Map<string, string>();
  for (const message of messages) {
    const facts = messageFacts(message);
    if (facts === NO_FACTS) continue;
    for (const peer of facts.peers) peers.set(messagePeerKey(peer), peer);
    const messageId = message.id ?? "";
    if (facts.reply?.computerId) remoteTargets.set(facts.reply.watchId, facts.reply);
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
    peers,
    remoteTargets,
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
 * "Sent to" card for `peer`, or the received prompt itself. `null`
 * when it is not loaded.
 */
export function sessionReplyTargetMessageId(
  index: SessionMessageReplyIndex,
  inReplyTo: string | null | undefined,
  peer: SessionReplyPeer,
  replyDirection: "incoming" | "outgoing"
): string | null {
  if (!inReplyTo) return null;
  const originals =
    replyDirection === "incoming" ? index.sentByMessageId : index.receivedByMessageId;
  return originals.get(sessionReplyKey(peer, inReplyTo)) ?? null;
}
