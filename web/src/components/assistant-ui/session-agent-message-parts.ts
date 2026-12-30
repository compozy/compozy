// Pure helpers mapping an assistant message's parts and transcript rows onto `AgentMessageIndex`,
// shared by placement (`session-assistant-message.logic.ts`), row height estimates
// (`timeline-row-estimates.ts`), and the transcript row views.

import { getLocale, type Locale } from "@compozy/i18n";
import { createContext } from "react";

import type { SessionWindowDrawerStore } from "@/systems/session/contexts/session-window-drawer-store";
import {
  transcriptRowKey,
  type AgentMessageIndex,
  type AgentMessageMark,
} from "@/systems/session/lib/agent-message-types";
import { sessionSentMessagePart } from "@/systems/session/lib/session-message-payload";
import type {
  SessionTimelineDataPart,
  SessionTimelinePart,
} from "@/systems/session/lib/session-timeline-parts";
import {
  PROMPT_ACCEPTED_MARKER,
  PROMPT_STEERED_MARKER,
  PROMPT_SUPERSEDED_MARKER,
} from "@/systems/session/lib/steer-marker";
import type { SteerProvenanceIndex } from "@/systems/session/lib/steer-provenance";
import {
  isRecord,
  stringField,
  toTimelineParts,
} from "@/systems/session/lib/timeline-message-parts";

import { deriveSessionRowsForIndex, type SessionRowsForIndex } from "./session-timeline.logic";

/**
 * The thread message id that owns the rows inside `AssistantMessageTimeline`, so row views
 * rendered outside a message provider (such as subagent activity lists) stay safe.
 */
export const TimelineMessageIdContext = createContext<string | null>(null);

export type AgentMessageRowResolution =
  | { kind: "mark"; mark: AgentMessageMark }
  | { kind: "hidden" }
  | null;

/** Resolves whether a transcript row draws a mark, hides itself, or renders its card as usual. */
export function resolveAgentMessageRow(
  drawer: SessionWindowDrawerStore | null,
  index: AgentMessageIndex | null,
  messageId: string | null,
  rowId: string | null
): AgentMessageRowResolution {
  if (!drawer || !index || !messageId) return null;
  const key = transcriptRowKey(messageId, rowId);
  const mark = index.markByAnchor.get(key);
  if (mark) return { kind: "mark", mark };
  if (index.hidden.has(key)) return { kind: "hidden" };
  return null;
}

const STEER_MARKER_KINDS = new Set([
  PROMPT_STEERED_MARKER,
  PROMPT_SUPERSEDED_MARKER,
  PROMPT_ACCEPTED_MARKER,
]);

function steerMarkerData(part: Record<string, unknown>): Record<string, unknown> | null {
  const isEvent =
    part.type === "data-compozy-event" || (part.type === "data" && part.name === "compozy-event");
  if (!isEvent || !isRecord(part.data) || !isRecord(part.data.marker)) return null;
  return STEER_MARKER_KINDS.has(String(part.data.marker.kind)) ? part.data : null;
}

export interface AgentMessagePartSets {
  hiddenParts: ReadonlySet<unknown>;
  hiddenSendIds: ReadonlySet<string>;
  anchorParts: ReadonlySet<unknown>;
  anchorSendIds: ReadonlySet<string>;
}

const NO_AGENT_MESSAGE_PARTS: AgentMessagePartSets = {
  hiddenParts: new Set(),
  hiddenSendIds: new Set(),
  anchorParts: new Set(),
  anchorSendIds: new Set(),
};

const EMPTY_SESSION_ROWS_FOR_INDEX: SessionRowsForIndex = {
  rows: [],
  operatorBoundaryBeforeRowIds: new Set(),
  trailingOperatorBoundary: false,
};

// Shared unfolded row cache across row indexing (`agent-message-rows.ts`) and placement
// (`agentMessagePartsOf`), keyed by immutable content identity plus message ID, locale, and
// stable steer provenance.
const derivedRowsByContent = new WeakMap<
  readonly unknown[],
  {
    messageId: string;
    locale: Locale;
    provenance: SteerProvenanceIndex;
    derived: SessionRowsForIndex;
  }
>();

/** Single cached unfolded row derivation shared by `agent-message-rows.ts` and placement. */
export function derivedAssistantRowsForIndex(
  message: { id: string; content?: unknown },
  locale: Locale,
  provenance: SteerProvenanceIndex
): SessionRowsForIndex {
  const { content } = message;
  if (!Array.isArray(content)) return EMPTY_SESSION_ROWS_FOR_INDEX;
  const cached = derivedRowsByContent.get(content);
  if (
    cached &&
    cached.messageId === message.id &&
    cached.locale === locale &&
    cached.provenance === provenance
  ) {
    return cached.derived;
  }
  // Never pass live/settled fold options: a row class never changes when a turn settles.
  const derived = deriveSessionRowsForIndex(toTimelineParts(message), locale, provenance);
  derivedRowsByContent.set(content, {
    messageId: message.id,
    locale,
    provenance,
    derived,
  });
  return derived;
}

type SteerPartRoleMap = ReadonlyMap<string, ReadonlyMap<unknown, "hidden" | "anchor">>;

function buildSteerPartRoles(
  message: { id: string; content: readonly unknown[] },
  provenance: SteerProvenanceIndex,
  agentMessages: AgentMessageIndex
): SteerPartRoleMap {
  const roles = new Map<string, Map<unknown, "hidden" | "anchor">>();
  const { rows } = derivedAssistantRowsForIndex(message, getLocale(), provenance);
  for (const row of rows) {
    if (row.kind !== "data") continue;
    const key = transcriptRowKey(message.id, row.id);
    const role = agentMessages.hidden.has(key)
      ? "hidden"
      : agentMessages.markByAnchor.has(key)
        ? "anchor"
        : null;
    if (role === null) continue;
    for (const member of row.parts) {
      let byData = roles.get(member.id);
      if (!byData) {
        byData = new Map();
        roles.set(member.id, byData);
      }
      byData.set(member.data, role);
    }
  }
  return roles;
}

/** Partitions an assistant message's raw parts into hidden vs anchor agent-message rows. */
export function agentMessagePartsOf(
  message: { id: string; content?: unknown },
  provenance: SteerProvenanceIndex,
  agentMessages: AgentMessageIndex | null | undefined
): AgentMessagePartSets {
  if (
    !agentMessages ||
    !Array.isArray(message.content) ||
    (agentMessages.hidden.size === 0 && agentMessages.markByAnchor.size === 0)
  ) {
    return NO_AGENT_MESSAGE_PARTS;
  }
  let hiddenParts: Set<unknown> | null = null;
  let hiddenSendIds: Set<string> | null = null;
  let anchorParts: Set<unknown> | null = null;
  let anchorSendIds: Set<string> | null = null;
  let steerRoles: SteerPartRoleMap | null = null;
  for (let index = 0; index < message.content.length; index += 1) {
    const part = message.content[index];
    if (!isRecord(part) || typeof part.type !== "string") continue;
    const partId =
      stringField(part, "id") ?? stringField(part, "toolCallId") ?? `${message.id}:${index}`;
    const name = part.type === "data" ? `data-${stringField(part, "name") ?? ""}` : part.type;
    const sent = sessionSentMessagePart(name, part.data);
    if (sent) {
      const key = transcriptRowKey(message.id, `session-message:${sent.toolCallId || partId}`);
      if (agentMessages.hidden.has(key)) {
        (hiddenParts ??= new Set()).add(part);
        if (sent.toolCallId) (hiddenSendIds ??= new Set()).add(sent.toolCallId);
      } else if (agentMessages.markByAnchor.has(key)) {
        (anchorParts ??= new Set()).add(part);
        if (sent.toolCallId) (anchorSendIds ??= new Set()).add(sent.toolCallId);
      }
      continue;
    }
    const steer = steerMarkerData(part);
    if (steer === null) continue;
    const render = provenance.renderFor(steer);
    if (
      render?.kind !== "receipt" ||
      !render.provenance.sender ||
      "source" in render.provenance.sender
    ) {
      continue;
    }
    steerRoles ??= buildSteerPartRoles(
      { id: message.id, content: message.content },
      provenance,
      agentMessages
    );
    const role = steerRoles.get(partId)?.get(part.data);
    if (role === "hidden") {
      (hiddenParts ??= new Set()).add(part);
    } else if (role === "anchor") {
      (anchorParts ??= new Set()).add(part);
    }
  }
  if (!hiddenParts && !anchorParts) return NO_AGENT_MESSAGE_PARTS;
  return {
    hiddenParts: hiddenParts ?? NO_AGENT_MESSAGE_PARTS.hiddenParts,
    hiddenSendIds: hiddenSendIds ?? NO_AGENT_MESSAGE_PARTS.hiddenSendIds,
    anchorParts: anchorParts ?? NO_AGENT_MESSAGE_PARTS.anchorParts,
    anchorSendIds: anchorSendIds ?? NO_AGENT_MESSAGE_PARTS.anchorSendIds,
  };
}

/** Removes matched agent-message parts and their paired `tool-call` parts from a content list. */
export function withoutAgentMessageParts(
  content: unknown,
  excludedParts: ReadonlySet<unknown>,
  excludedSendIds: ReadonlySet<string>
): unknown {
  if (!Array.isArray(content) || (excludedParts.size === 0 && excludedSendIds.size === 0)) {
    return content;
  }
  return content.filter(part => {
    if (excludedParts.has(part)) return false;
    if (excludedSendIds.size > 0 && isRecord(part) && part.type === "tool-call") {
      const callId = stringField(part, "toolCallId");
      if (callId && excludedSendIds.has(callId)) return false;
    }
    return true;
  });
}

/** Whether a timeline data part inside an assistant message is a mark anchor or hidden row. */
export function assistantDataPartMarkRole(
  part: SessionTimelineDataPart,
  messageId: string,
  agentMessages: AgentMessageIndex
): "anchor" | "hidden" | null {
  const sent = sessionSentMessagePart(part.name, part.data);
  if (sent) {
    const key = transcriptRowKey(messageId, `session-message:${sent.toolCallId || part.id}`);
    if (agentMessages.markByAnchor.has(key)) return "anchor";
    if (agentMessages.hidden.has(key)) return "hidden";
    return null;
  }
  const key = transcriptRowKey(messageId, `data:${part.id}`);
  if (agentMessages.markByAnchor.has(key)) return "anchor";
  if (agentMessages.hidden.has(key)) return "hidden";
  return null;
}

/** Tool call IDs of sent-message parts owned by marks or hidden rows in this assistant message. */
export function managedSendToolCallIds(
  parts: readonly SessionTimelinePart[],
  messageId: string,
  agentMessages: AgentMessageIndex
): ReadonlySet<string> | null {
  let ids: Set<string> | null = null;
  for (const part of parts) {
    if (part.parentToolCallId || part.kind !== "data") continue;
    const sent = sessionSentMessagePart(part.name, part.data);
    if (!sent || sent.toolCallId === "") continue;
    const key = transcriptRowKey(messageId, `session-message:${sent.toolCallId || part.id}`);
    if (agentMessages.hidden.has(key) || agentMessages.markByAnchor.has(key)) {
      (ids ??= new Set()).add(sent.toolCallId);
    }
  }
  return ids;
}
