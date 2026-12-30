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
import {
  SESSION_MESSAGE_PART_NAME,
  sessionSendKey,
  sessionSentMessagePart,
} from "@/systems/session/lib/session-message-payload";
import type {
  SessionFindMatchSource,
  SessionSequenceEntry,
} from "@/systems/session/lib/session-navigation-transcript";
import { isRecord, partTurnId, stringField } from "@/systems/session/lib/timeline-message-parts";

/** A find match that lives behind a mark in the transcript and opens in the messages drawer. */
export interface HiddenAgentMessageTarget {
  item: AgentMessageItem;
  mark: AgentMessageMark;
  /** The thread message hosting `mark.anchor`, scrolled into view so the lit mark stays visible. */
  anchorMessageId: string | null;
}

const AGENT_MESSAGE_MARK_SELECTOR = '[data-testid="agent-message-mark"][data-anchor]';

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

/**
 * Locates the specific agent message mark inside a host transcript row so a tall assistant
 * message with several marks scrolls to the mark carrying the matched item rather than the top
 * of the whole row. Uses `selectNodeContents` so `range.commonAncestorContainer` is the mark.
 */
export function locateAgentMessageMark(row: HTMLElement, anchor: TranscriptRowKey): Range | null {
  for (const mark of row.querySelectorAll<HTMLElement>(AGENT_MESSAGE_MARK_SELECTOR)) {
    if (mark.dataset.anchor !== anchor) continue;
    const range = row.ownerDocument.createRange();
    range.selectNodeContents(mark);
    return range;
  }
  return null;
}

/** Clears Find search highlights from the open messages drawer without closing or re-ringing it. */
export function clearDrawerFindNeedles(drawerStore: SessionWindowDrawerStore | null): void {
  if (!drawerStore) return;
  const target = drawerStore.getSnapshot().context.messages.target;
  if (!target?.needles?.length) return;
  drawerStore.trigger.messagesShown({ itemKey: target.itemKey, ring: false });
}

/** Updates Find search highlights on the open drawer target when Find is still parked on it. */
export function syncDrawerFindNeedles(
  drawerStore: SessionWindowDrawerStore | null,
  itemKey: string,
  needles: readonly string[]
): void {
  if (!drawerStore) return;
  const target = drawerStore.getSnapshot().context.messages.target;
  if (!target || target.itemKey !== itemKey) return;
  const nextNeedles = needles.length > 0 ? needles : undefined;
  if (sameNeedles(target.needles, nextNeedles)) return;
  drawerStore.trigger.messagesShown({
    itemKey: target.itemKey,
    ring: false,
    ...(nextNeedles ? { needles: nextNeedles } : {}),
  });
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
