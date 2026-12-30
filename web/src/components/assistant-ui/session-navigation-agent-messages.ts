import { resolveSessionTitle } from "@compozy/client-core";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_status";
import type { QueryClient } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";
import type { SessionWindowDrawerStore } from "@/systems/session/contexts/session-window-drawer-store";
import { itemOfRow } from "@/systems/session/lib/agent-message-index";
import {
  type AgentMessageIndex,
  type AgentMessageItem,
  type AgentMessageMark,
  parseTranscriptRowKey,
  transcriptRowKey,
  type TranscriptRowKey,
} from "@/systems/session/lib/agent-message-types";
import { sessionKeys } from "@/systems/session/lib/query-keys";
import {
  SESSION_MESSAGE_PART_NAME,
  sessionMessageOrigin,
  sessionReplyMeta,
  sessionSendKey,
  sessionSentMessagePart,
} from "@/systems/session/lib/session-message-payload";
import type {
  SessionFindMatchSource,
  SessionSequenceEntry,
} from "@/systems/session/lib/session-navigation-transcript";
import { isRecord, partTurnId, stringField } from "@/systems/session/lib/timeline-message-parts";
import type { SessionPayload } from "@/systems/session/types";

/** A find match that lives behind a mark in the transcript and opens in the messages drawer. */
export interface HiddenAgentMessageTarget {
  item: AgentMessageItem;
  mark: AgentMessageMark;
  /** The thread message hosting `mark.anchor`, scrolled into view so the lit mark stays visible. */
  anchorMessageId: string | null;
}

function sameNeedles(
  left: readonly string[] | undefined,
  right: readonly string[] | undefined
): boolean {
  const a = left ?? [];
  const b = right ?? [];
  if (a.length !== b.length) return false;
  for (let i = 0; i < a.length; i += 1) {
    if (a[i] !== b[i]) return false;
  }
  return true;
}

/** Clears Find search highlights from the open messages drawer without moving or closing it. */
export function clearDrawerFindNeedles(drawerStore: SessionWindowDrawerStore | null): void {
  if (!drawerStore) return;
  const target = drawerStore.getSnapshot().context.messages.target;
  if (!target?.needles?.length) return;
  drawerStore.trigger.messagesHighlighted({ needles: null });
}

/** Updates Find search highlights on the open drawer target while Find is parked on it. */
export function syncDrawerFindNeedles(
  drawerStore: SessionWindowDrawerStore | null,
  itemKey: string,
  needles: readonly string[]
): void {
  if (!drawerStore) return;
  const target = drawerStore.getSnapshot().context.messages.target;
  if (!target || target.itemKey !== itemKey) return;
  const nextNeedles = needles.length > 0 ? needles : null;
  if (sameNeedles(target.needles, nextNeedles ?? undefined)) return;
  drawerStore.trigger.messagesHighlighted({ needles: nextNeedles });
}

function markedItemTarget(
  index: AgentMessageIndex,
  item: AgentMessageItem | null | undefined
): HiddenAgentMessageTarget | null {
  if (!item) return null;
  const mark = index.markOfItem.get(item.key);
  if (!mark) return null;
  const parsed = parseTranscriptRowKey(mark.anchor);
  const anchorMessageId = parsed && parsed.messageId.length > 0 ? parsed.messageId : null;
  return { item, mark, anchorMessageId };
}

function markedRowTarget(
  index: AgentMessageIndex,
  row: TranscriptRowKey
): HiddenAgentMessageTarget | null {
  return markedItemTarget(index, itemOfRow(index, row));
}

function dataPartName(part: Record<string, unknown>): string | null {
  const type = stringField(part, "type");
  if (type === "data") {
    const name = stringField(part, "name");
    return name ? `data-${name}` : null;
  }
  return type?.startsWith("data-") ? type : null;
}

function sentRowIdOfPart(part: Record<string, unknown>): string | null {
  const sent = sessionSentMessagePart(SESSION_MESSAGE_PART_NAME, part.data);
  const id = sent?.toolCallId || stringField(part, "id") || "";
  return id ? `session-message:${id}` : null;
}

/**
 * Resolves whether a landed navigation entry belongs to an agent message hidden behind a mark
 * (or anchored by one). Opening messages (R4) and own-text answers (R5) are absent from
 * `markOfItem`, so they stay in the transcript and return `null`.
 */
export function findHiddenAgentMessage(
  index: AgentMessageIndex,
  entry: SessionSequenceEntry,
  source: SessionFindMatchSource | null
): HiddenAgentMessageTarget | null {
  if (entry.role !== "assistant") {
    return markedRowTarget(index, transcriptRowKey(entry.messageId, null));
  }

  if (source !== null) {
    const part = entry.parts[source.partIndex];
    if (source.kind === "tool" && source.toolCallId) {
      const direct = markedRowTarget(
        index,
        transcriptRowKey(entry.messageId, `session-message:${source.toolCallId}`)
      );
      if (direct) return direct;
      // A split send keeps the tool call in an earlier message while its `data-compozy-session-message`
      // part lands in a later message; resolve it by `sessionSendKey`.
      const turnId = isRecord(part) ? partTurnId(part, entry.messageId) : entry.turnId;
      return markedItemTarget(
        index,
        index.itemByKey.get(sessionSendKey(turnId ?? entry.turnId, source.toolCallId))
      );
    }
    if (source.kind === "data" && isRecord(part)) {
      if (dataPartName(part) === SESSION_MESSAGE_PART_NAME) {
        const rowId = sentRowIdOfPart(part);
        if (rowId) {
          const direct = markedRowTarget(index, transcriptRowKey(entry.messageId, rowId));
          if (direct) return direct;
        }
      }
      const partId =
        stringField(part, "id") ??
        stringField(part, "toolCallId") ??
        `${entry.messageId}:${source.partIndex}`;
      return markedRowTarget(index, transcriptRowKey(entry.messageId, `data:${partId}`));
    }
    return null;
  }

  const whole = markedRowTarget(index, transcriptRowKey(entry.messageId, null));
  if (whole) return whole;
  // Older matches without a `part_index` only fall back to a hidden sent message when the
  // assistant entry carries no visible text of its own.
  const hasVisibleText = entry.parts.some(
    part => isRecord(part) && stringField(part, "type") === "text"
  );
  if (hasVisibleText) return null;
  for (const part of entry.parts) {
    if (!isRecord(part) || dataPartName(part) !== SESSION_MESSAGE_PART_NAME) continue;
    const rowId = sentRowIdOfPart(part);
    if (!rowId) continue;
    const target = markedRowTarget(index, transcriptRowKey(entry.messageId, rowId));
    if (target) return target;
  }
  return null;
}

export interface FindMatchSenderPeer {
  sessionId: string;
  workspaceId: string;
  agentName: string | null;
  titleAtSend: string | null;
  computerId?: string;
  computerName?: string;
}

export interface ResolveFindMatchSenderOptions {
  agentMessages: AgentMessageIndex | null;
  entry: SessionSequenceEntry | undefined;
  source: SessionFindMatchSource | null;
  locale: Locale;
  queryClient: QueryClient;
  workspaceId: string;
  computerId?: ComputerId;
  resolveAgentLabel: (agentName: string) => string;
}

function cachedPeerTitle(
  peer: FindMatchSenderPeer,
  {
    computerId,
    queryClient,
    resolveAgentLabel,
    workspaceId,
  }: Pick<
    ResolveFindMatchSenderOptions,
    "computerId" | "queryClient" | "resolveAgentLabel" | "workspaceId"
  >
): string | null {
  const targetComputer = peer.computerId ?? (peer.computerName ? null : computerId);
  const sameComputer = !peer.computerId && !peer.computerName;
  const targetWorkspace = peer.workspaceId || (sameComputer ? workspaceId : "");
  if (targetComputer === null || !targetWorkspace || !peer.sessionId) return null;
  const cached = queryClient.getQueryData<SessionPayload>(
    sessionKeys.forComputer(targetComputer).detail(targetWorkspace, peer.sessionId)
  );
  if (!cached) return null;
  return resolveSessionTitle(cached, resolveAgentLabel);
}

function peerWriterName(peer: FindMatchSenderPeer, options: ResolveFindMatchSenderOptions): string {
  const liveTitle = cachedPeerTitle(peer, options)?.trim();
  if (liveTitle) return liveTitle;
  const recorded = peer.titleAtSend?.trim();
  if (recorded) return recorded;
  const agent = peer.agentName?.trim();
  if (agent) {
    const label = options.resolveAgentLabel(agent).trim();
    if (label) return label;
  }
  const sessionId = peer.sessionId.trim();
  if (sessionId) return sessionId;
  return m.session_status_from_another_session({}, { locale: options.locale });
}

function inboundPeerForEntry(
  agentMessages: AgentMessageIndex | null,
  entry: SessionSequenceEntry,
  source: SessionFindMatchSource | null
): { resolved: true; peer: FindMatchSenderPeer | null } | { resolved: false } {
  if (!agentMessages) return { resolved: false };
  const hidden = findHiddenAgentMessage(agentMessages, entry, source);
  if (hidden) {
    return {
      resolved: true,
      peer: hidden.item.direction === "in" ? (hidden.item.peers[0] ?? null) : null,
    };
  }
  if (entry.role !== "assistant") {
    const direct = itemOfRow(agentMessages, transcriptRowKey(entry.messageId, null));
    if (direct) {
      return {
        resolved: true,
        peer: direct.direction === "in" ? (direct.peers[0] ?? null) : null,
      };
    }
  }
  return { resolved: false };
}

function metadataPeerForEntry(entry: SessionSequenceEntry): FindMatchSenderPeer | null {
  const origin = sessionMessageOrigin(entry.metadata);
  if (origin) {
    return {
      agentName: origin.agentName,
      computerId: origin.computerId,
      computerName: origin.computerName,
      sessionId: origin.sessionId,
      titleAtSend: origin.titleAtSend,
      workspaceId: origin.workspaceId,
    };
  }
  const reply = sessionReplyMeta(entry.metadata);
  if (reply) {
    return {
      agentName: reply.targetAgentName,
      computerId: reply.computerId,
      computerName: reply.computerName,
      sessionId: reply.targetSessionId,
      titleAtSend: reply.targetTitle ?? null,
      workspaceId: reply.targetWorkspaceId,
    };
  }
  return null;
}

/**
 * Resolves the writing agent's display name for a Find match from another session, or `null` when
 * the match belongs to the operator or this session's own agent.
 */
export function resolveFindMatchSender(options: ResolveFindMatchSenderOptions): string | null {
  const { agentMessages, entry, source } = options;
  if (!entry) return null;
  const fromIndex = inboundPeerForEntry(agentMessages, entry, source);
  if (fromIndex.resolved) {
    return fromIndex.peer ? peerWriterName(fromIndex.peer, options) : null;
  }
  const fromMetadata = metadataPeerForEntry(entry);
  return fromMetadata ? peerWriterName(fromMetadata, options) : null;
}
