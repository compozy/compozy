// Second-pass link, wait and held resolution for the agent message index (R6, R9, R14).

import {
  assistantMessageIsRunning,
  peerFromRecipient,
  type MessageIndexFacts,
  type SentPartFact,
} from "./agent-message-facts";
import type { AgentMessageItem, AgentMessageSourceMessage } from "./agent-message-types";
import type {
  SessionMessageOrigin,
  SessionReplyMeta,
  SessionReplyOutcome,
} from "./session-message-payload";
import { sessionReplyKey, sessionSentPeer } from "./session-message-replies";
import type { ReplyRecipient } from "./session-sent-replies";
import type { SessionTurnOutcomes } from "./session-turn-outcomes";
import type { SteerProvenance } from "./steer-provenance";

export interface PendingAgentMessageItem {
  item: AgentMessageItem;
  messageIndex: number;
  messageTurnId: string | null;
  authoredId: string;
  origin?: SessionMessageOrigin;
  sent?: SentPartFact;
  reply?: SessionReplyMeta;
  answerRecords?: readonly ReplyRecipient[];
  steer?: SteerProvenance;
}

export function isSessionSteerSender(
  sender: SteerProvenance["sender"]
): sender is SessionMessageOrigin {
  return sender !== undefined && !("source" in sender);
}

function replyWatchList(reply: SessionReplyMeta): readonly string[] {
  if (!reply.watchIds || reply.watchIds.length === 0) return [reply.watchId];
  return [...new Set<string>([reply.watchId, ...reply.watchIds])];
}

interface WatchResolution {
  finalOutcomes: Map<string, SessionReplyOutcome>;
  incomingInReplyToKeys: Set<string>;
  outgoingInReplyToKeys: Set<string>;
  finalAnswerWatchIds: Set<string>;
  finalAnswerReplyKeys: Set<string>;
}

function collectWatchResolution(allFacts: readonly MessageIndexFacts[]): WatchResolution {
  const finalOutcomes = new Map<string, SessionReplyOutcome>();
  const incomingInReplyToKeys = new Set<string>();
  const outgoingInReplyToKeys = new Set<string>();
  const finalAnswerWatchIds = new Set<string>();
  const finalAnswerReplyKeys = new Set<string>();

  for (const facts of allFacts) {
    if (facts.reply) {
      for (const watchId of replyWatchList(facts.reply)) {
        // An interim reply wake leaves its own watch open while closing any other watch in `watchIds`.
        if (facts.reply.interim === true && watchId === facts.reply.watchId) continue;
        finalOutcomes.set(watchId, facts.reply.outcome);
      }
    }
    if (facts.origin?.inReplyTo) {
      incomingInReplyToKeys.add(sessionReplyKey(facts.origin, facts.origin.inReplyTo));
    }
    for (const sentFact of facts.sentByRowId.values()) {
      if (sentFact.part.inReplyTo) {
        outgoingInReplyToKeys.add(
          sessionReplyKey(sessionSentPeer(sentFact.part), sentFact.part.inReplyTo)
        );
      }
    }
    for (const entry of facts.sentReplies) {
      if (entry.interim) continue;
      const watchId = entry.watch_id?.trim();
      if (watchId) finalAnswerWatchIds.add(watchId);
      const messageId = entry.message_id?.trim();
      if (messageId) {
        finalAnswerReplyKeys.add(sessionReplyKey(peerFromRecipient(entry), messageId));
      }
    }
  }

  return {
    finalOutcomes,
    incomingInReplyToKeys,
    outgoingInReplyToKeys,
    finalAnswerWatchIds,
    finalAnswerReplyKeys,
  };
}

function collectRunningTurns(
  messages: readonly AgentMessageSourceMessage[],
  allFacts: readonly MessageIndexFacts[],
  turnOutcomes: SessionTurnOutcomes
): { runningTurns: Set<string>; runningAssistantIndices: Set<number> } {
  const runningTurns = new Set<string>();
  const runningAssistantIndices = new Set<number>();
  for (let index = 0; index < messages.length; index += 1) {
    const message = messages[index]!;
    if (message.role !== "assistant") continue;
    const facts = allFacts[index]!;
    if (!assistantMessageIsRunning(facts, turnOutcomes)) continue;
    runningAssistantIndices.add(index);
    runningTurns.add(message.id);
    for (const turnId of facts.turnIds) runningTurns.add(turnId);
  }
  return { runningTurns, runningAssistantIndices };
}

function isReceivedTurnRunning(
  pending: PendingAgentMessageItem,
  messages: readonly AgentMessageSourceMessage[],
  allFacts: readonly MessageIndexFacts[],
  runningTurns: ReadonlySet<string>,
  runningAssistantIndices: ReadonlySet<number>,
  sessionRunning: boolean
): boolean {
  const turnId = pending.steer?.targetTurnId ?? pending.messageTurnId;
  if (turnId && runningTurns.has(turnId)) return true;

  let sawSettledAssistant = false;
  let sawLaterTurn = false;
  for (let index = pending.messageIndex + 1; index < messages.length; index += 1) {
    const next = messages[index]!;
    const nextFacts = allFacts[index]!;
    if (next.role === "user") {
      if (turnId && nextFacts.turnId === turnId) continue;
      sawLaterTurn = true;
      break;
    }
    if (next.role === "assistant") {
      const sameTurn =
        !turnId ||
        next.id === turnId ||
        nextFacts.turnId === turnId ||
        nextFacts.turnIds.has(turnId);
      if (!sameTurn) continue;
      if (runningAssistantIndices.has(index)) return true;
      sawSettledAssistant = true;
    }
  }
  return sessionRunning && !sawSettledAssistant && !sawLaterTurn;
}

/** Resolves `answers`, `wait`, and `held` across every collected item in a single pass. */
export function resolveAgentMessageLinks(
  pendingItems: readonly PendingAgentMessageItem[],
  messages: readonly AgentMessageSourceMessage[],
  allFacts: readonly MessageIndexFacts[],
  turnOutcomes: SessionTurnOutcomes,
  sessionRunning: boolean
): void {
  const resolution = collectWatchResolution(allFacts);
  const { runningTurns, runningAssistantIndices } = collectRunningTurns(
    messages,
    allFacts,
    turnOutcomes
  );

  const sentKeyByReplyKey = new Map<string, string>();
  const sentKeyByWatchId = new Map<string, string>();
  const receivedKeyByReplyKey = new Map<string, string>();
  const receivedKeyByWatchId = new Map<string, string>();

  for (const pending of pendingItems) {
    if (pending.sent) {
      const part = pending.sent.part;
      if (part.messageId) {
        sentKeyByReplyKey.set(
          sessionReplyKey(sessionSentPeer(part), part.messageId),
          pending.item.key
        );
      }
      if (part.replyWatchId) sentKeyByWatchId.set(part.replyWatchId, pending.item.key);
    } else if (pending.origin) {
      receivedKeyByReplyKey.set(
        sessionReplyKey(pending.origin, pending.authoredId),
        pending.item.key
      );
      if (pending.origin.replyWatchId) {
        receivedKeyByWatchId.set(pending.origin.replyWatchId, pending.item.key);
      }
    }
  }

  for (const pending of pendingItems) {
    const { item } = pending;
    const linked = new Set<string>();
    const link = (targetKey: string | undefined) => {
      if (targetKey && targetKey !== item.key) linked.add(targetKey);
    };

    if (pending.sent) {
      const part = pending.sent.part;
      if (part.inReplyTo) {
        link(receivedKeyByReplyKey.get(sessionReplyKey(sessionSentPeer(part), part.inReplyTo)));
      }
      const replyKey =
        part.messageId === null ? null : sessionReplyKey(sessionSentPeer(part), part.messageId);
      const explicitAnswered = replyKey !== null && resolution.incomingInReplyToKeys.has(replyKey);

      let wait: AgentMessageItem["wait"] = null;
      if (item.send === "sent" && part.replyWatchId !== null) {
        const outcome = resolution.finalOutcomes.get(part.replyWatchId);
        if (outcome && !(outcome === "expired" && explicitAnswered)) {
          wait = outcome;
        } else if (explicitAnswered) {
          wait = "completed";
        } else {
          wait = "open";
        }
      }
      const hasAnswer = (wait !== null && wait !== "open") || explicitAnswered;
      item.wait = wait;
      item.held = part.held && item.send !== "failed" && !hasAnswer;
    } else if (pending.reply) {
      for (const watchId of replyWatchList(pending.reply)) {
        link(sentKeyByWatchId.get(watchId));
      }
    } else if (pending.answerRecords) {
      for (const entry of pending.answerRecords) {
        const watchId = entry.watch_id?.trim();
        const messageId = entry.message_id?.trim();
        const byWatch = watchId ? receivedKeyByWatchId.get(watchId) : undefined;
        const byMessage = messageId
          ? receivedKeyByReplyKey.get(sessionReplyKey(peerFromRecipient(entry), messageId))
          : undefined;
        link(byWatch ?? byMessage);
      }
    } else if (pending.origin) {
      if (pending.origin.inReplyTo) {
        link(sentKeyByReplyKey.get(sessionReplyKey(pending.origin, pending.origin.inReplyTo)));
      }
      const requested = pending.origin.notifyOnComplete || pending.origin.replyWatchId !== null;
      if (requested && pending.steer?.kind !== "superseded") {
        const replyKey = sessionReplyKey(pending.origin, pending.authoredId);
        const answered =
          (pending.origin.replyWatchId !== null &&
            resolution.finalAnswerWatchIds.has(pending.origin.replyWatchId)) ||
          resolution.finalAnswerReplyKeys.has(replyKey) ||
          resolution.outgoingInReplyToKeys.has(replyKey);
        if (
          !answered &&
          isReceivedTurnRunning(
            pending,
            messages,
            allFacts,
            runningTurns,
            runningAssistantIndices,
            sessionRunning
          )
        ) {
          item.wait = "open";
        }
      }
    }

    if (linked.size > 0) item.answers = [...linked];
  }
}
