// Adapter from the transcript's own row derivation (`deriveSessionRows`) to the four row classes
// that `agentMessageIndex` consumes. One row derivation: `lib` never derives rows a second time,
// and a row class never depends on whether a turn is live or settled.

import {
  isAgentEventPayload,
  isClarifyEventData,
  isCompactionItemData,
  isSessionReportData,
} from "@compozy/client-core";
import { getLocale, type Locale } from "@compozy/i18n";

import type {
  AgentMessageRow,
  AgentMessageSourceMessage,
  AgentMessageSteerReceipt,
} from "@/systems/session/lib/agent-message-types";
import {
  isFileMutationUnverifiedEvent,
  isSessionErrorEvent,
} from "@/systems/session/lib/runtime-activity-notice";
import { MCP_RELOADED_EVENT_TYPE } from "@/systems/session/lib/session-mcp-reload-event";
import {
  isOperatorPrompt,
  sessionMessageOrigin,
  sessionSendKey,
  sessionSentMessagePart,
} from "@/systems/session/lib/session-message-payload";
import {
  sessionMessageReplyIndex,
  type SessionMessageReplyIndex,
} from "@/systems/session/lib/session-message-replies";
import { sessionMessageWake } from "@/systems/session/lib/session-message-wakes";
import {
  emptySteerProvenance,
  type SteerProvenanceIndex,
} from "@/systems/session/lib/steer-provenance";
import {
  isRecord,
  stringField,
  toTimelineParts,
} from "@/systems/session/lib/timeline-message-parts";

import type { ExpiredInteractionsMap } from "./session-assistant-message.logic";
import { isAutomaticApproval, isCompozyPermissionData } from "./session-timeline-permissions";
import {
  deriveSessionRowsForIndex,
  type SessionDataRow,
  type SessionRow,
  type SessionRowsForIndex,
  type SessionTextRow,
  type SessionWorkRow,
} from "./session-timeline.logic";

export interface AgentMessageRowsContext {
  locale?: Locale;
  provenance?: SteerProvenanceIndex;
  expiredInteractions?: ExpiredInteractionsMap;
}

const WHOLE_MESSAGE_ROW: readonly AgentMessageRow[] = [{ rowId: null, class: "message" }];
const WHOLE_ENDS_MARK_ROW: readonly AgentMessageRow[] = [{ rowId: null, class: "ends-mark" }];
const NO_ROWS: readonly AgentMessageRow[] = [];
const MESSAGE_ERROR_ROW: AgentMessageRow = { rowId: "message-error", class: "ends-mark" };

const TRAILING_PERMISSION_BOUNDARY_ROW: AgentMessageRow = {
  rowId: "permission-boundary:end",
  class: "ends-mark",
};

// Settled assistant messages keep their object identity across stream deltas, so their derived
// `SessionRow[]` list is computed once per message, locale, and stable steer provenance.
const derivedRowsByMessage = new WeakMap<
  object,
  { locale: Locale; provenance: SteerProvenanceIndex; derived: SessionRowsForIndex }
>();

function derivedAssistantRows(
  message: AgentMessageSourceMessage,
  locale: Locale,
  provenance: SteerProvenanceIndex
): SessionRowsForIndex {
  const cached = derivedRowsByMessage.get(message);
  if (cached && cached.locale === locale && cached.provenance === provenance) {
    return cached.derived;
  }
  // Never pass live/settled fold options: a row class never changes when a turn settles.
  const derived = deriveSessionRowsForIndex(toTimelineParts(message), locale, provenance);
  derivedRowsByMessage.set(message, { locale, provenance, derived });
  return derived;
}

function hasOperatorGroupPermission(row: SessionWorkRow): boolean {
  return row.entries.some(
    entry =>
      entry.kind === "data" &&
      entry.name === "data-compozy-permission" &&
      !isAutomaticApproval(entry)
  );
}

function messageFailed(message: AgentMessageSourceMessage): boolean {
  const status = message.status;
  return isRecord(status) && status.type === "incomplete" && status.reason === "error";
}

function parseTimestampMs(raw: string | undefined): number | null {
  if (!raw) return null;
  const parsed = Date.parse(raw);
  return Number.isFinite(parsed) ? parsed : null;
}

function steerPartTimestampMs(part: SessionDataRow["parts"][number]): number | null {
  if (isRecord(part.data) && isRecord(part.data.marker)) {
    const occurred = parseTimestampMs(stringField(part.data.marker, "occurred_at"));
    if (occurred !== null) return occurred;
  }
  return parseTimestampMs(part.timestamp);
}

function classifyDataRow(row: SessionDataRow, provenance: SteerProvenanceIndex): AgentMessageRow {
  if (row.part.name === "data-compozy-permission" && isCompozyPermissionData(row.part.data)) {
    return { rowId: row.id, class: "ends-mark" };
  }
  if (row.part.name === "data-compozy-report" && isSessionReportData(row.part.data)) {
    return { rowId: row.id, class: "ends-mark" };
  }
  if (row.part.name === "data-compozy-compaction" && isCompactionItemData(row.part.data)) {
    return { rowId: row.id, class: "ends-mark" };
  }
  if (row.part.name !== "data-compozy-event") return { rowId: row.id, class: "neutral" };
  if (isClarifyEventData(row.part.data)) return { rowId: row.id, class: "ends-mark" };

  if (isAgentEventPayload(row.part.data)) {
    const steerRender = provenance.renderFor(row.part.data);
    if (steerRender !== null) {
      const receipts: AgentMessageSteerReceipt[] = [];
      for (const part of row.parts) {
        if (!isAgentEventPayload(part.data)) continue;
        const render = provenance.renderFor(part.data);
        if (render?.kind !== "receipt") continue;
        receipts.push({
          partId: part.id,
          timestampMs: steerPartTimestampMs(part),
          turnId: part.turnId,
          provenance: render.provenance,
        });
      }
      if (receipts.length === 0) return { rowId: row.id, class: "neutral" };
      const allSessionSenders = receipts.every(
        entry => entry.provenance.sender !== undefined && !("source" in entry.provenance.sender)
      );
      return allSessionSenders
        ? { rowId: row.id, class: "message", receipts }
        : { rowId: row.id, class: "ends-mark" };
    }
    const endsMark = row.parts.some(part => {
      const data = part.data;
      if (!isAgentEventPayload(data)) return false;
      return (
        isClarifyEventData(data) ||
        isSessionErrorEvent(data) ||
        data.type === MCP_RELOADED_EVENT_TYPE ||
        isFileMutationUnverifiedEvent(data)
      );
    });
    if (endsMark) return { rowId: row.id, class: "ends-mark" };
  }

  return { rowId: row.id, class: "neutral" };
}

function textRowTimestampMs(row: SessionTextRow): number | null {
  let latest: number | null = null;
  for (const part of row.parts) {
    const ms = parseTimestampMs(part.timestamp);
    if (ms !== null) latest = ms;
  }
  return latest ?? parseTimestampMs(row.timestamp);
}

function classifySessionRow(
  message: AgentMessageSourceMessage,
  row: SessionRow,
  replyIndex: SessionMessageReplyIndex,
  provenance: SteerProvenanceIndex
): AgentMessageRow {
  switch (row.kind) {
    case "text":
      return row.part.text.trim().length > 0
        ? {
            rowId: row.id,
            class: "own-text",
            text: row.part.text,
            timestampMs: textRowTimestampMs(row),
          }
        : { rowId: row.id, class: "neutral" };
    case "session-message": {
      const sent = sessionSentMessagePart(row.part.name, row.part.data);
      if (!sent) return { rowId: row.id, class: "neutral" };
      if (sent.toolCallId !== "") {
        const owner = replyIndex.owners.get(
          sessionSendKey(row.turnId ?? message.id, sent.toolCallId)
        );
        if (owner !== undefined && owner.messageId !== message.id) {
          return { rowId: row.id, class: "neutral" };
        }
      }
      return { rowId: row.id, class: "message" };
    }
    case "component":
      return { rowId: row.id, class: "ends-mark" };
    case "work":
      return {
        rowId: row.id,
        class:
          (row.components && row.components.size > 0) || hasOperatorGroupPermission(row)
            ? "ends-mark"
            : "neutral",
      };
    case "data":
      return classifyDataRow(row, provenance);
    case "reasoning":
    case "live-tool":
    case "turn-fold":
    case "subagents":
    case "working":
    case "changed-files":
      return { rowId: row.id, class: "neutral" };
  }
}

/**
 * Builds the `rowsOf` adapter for `agentMessageIndex` over a loaded thread.
 * Accepts `expiredInteractions` alongside `provenance` so row derivation matches the transcript's
 * interaction boundaries without splitting or joining marks when a turn settles or expires.
 */
export function createAgentMessageRows(
  messages: readonly AgentMessageSourceMessage[],
  context: AgentMessageRowsContext = {}
): (message: AgentMessageSourceMessage) => readonly AgentMessageRow[] {
  const locale = context.locale ?? getLocale();
  const provenance = context.provenance ?? emptySteerProvenance();
  const replyIndex = sessionMessageReplyIndex(messages);
  // Pending questions and permissions end a mark from the moment they are recorded, whether
  // dock-only or expired, so `expiredInteractions` never changes a row's class.
  void context.expiredInteractions;

  return (message: AgentMessageSourceMessage): readonly AgentMessageRow[] => {
    const wake = sessionMessageWake(message.metadata, locale);
    if (wake !== null) {
      return wake.kind === "reply" ? WHOLE_MESSAGE_ROW : WHOLE_ENDS_MARK_ROW;
    }
    if (message.role === "user") {
      if (isOperatorPrompt(message.metadata)) return WHOLE_ENDS_MARK_ROW;
      return sessionMessageOrigin(message.metadata) ? WHOLE_MESSAGE_ROW : WHOLE_ENDS_MARK_ROW;
    }
    if (message.role !== "assistant") return NO_ROWS;

    const {
      rows: derived,
      operatorBoundaryBeforeRowIds,
      trailingOperatorBoundary,
    } = derivedAssistantRows(message, locale, provenance);
    const failed = messageFailed(message);
    if (derived.length === 0) {
      if (trailingOperatorBoundary && failed) {
        return [TRAILING_PERMISSION_BOUNDARY_ROW, MESSAGE_ERROR_ROW];
      }
      if (trailingOperatorBoundary) return [TRAILING_PERMISSION_BOUNDARY_ROW];
      return failed ? [MESSAGE_ERROR_ROW] : NO_ROWS;
    }
    const rows: AgentMessageRow[] = [];
    for (const row of derived) {
      if (operatorBoundaryBeforeRowIds.has(row.id)) {
        rows.push({ rowId: `permission-boundary:${row.id}`, class: "ends-mark" });
      }
      rows.push(classifySessionRow(message, row, replyIndex, provenance));
    }
    if (trailingOperatorBoundary) rows.push(TRAILING_PERMISSION_BOUNDARY_ROW);
    if (failed) rows.push(MESSAGE_ERROR_ROW);
    return rows;
  };
}
