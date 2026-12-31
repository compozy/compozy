// Builds the flat virtual list of rows for `AgentMessageList` from `AgentMessageIndex`.
// Pure over the index: computes sticky moment deduplication, 4-minute continuation grouping,
// and whether each item shows a recorded question box or an inferred context line.

import { contextOf } from "@/systems/session/lib/agent-message-index";
import type {
  AgentMessageIndex,
  AgentMessageItem,
  AgentMessageMoment,
  AgentMessagePeer,
  TranscriptRowKey,
} from "@/systems/session/lib/agent-message-types";

export const CONTINUATION_WINDOW_MS = 4 * 60_000;
export const OLDER_ROW_KEY = "agent-messages-older";

export type AgentMessageQuoteSpec =
  | { kind: "question"; item: AgentMessageItem }
  | { kind: "context"; item: AgentMessageItem };

export type AgentMessageDrawerRow =
  | { kind: "older"; key: typeof OLDER_ROW_KEY }
  | { kind: "moment"; key: string; moment: AgentMessageMoment }
  | {
      kind: "item";
      key: string;
      item: AgentMessageItem;
      continues: boolean;
      endsSection: boolean;
      quote: AgentMessageQuoteSpec | null;
    };

function samePeer(left: AgentMessagePeer, right: AgentMessagePeer): boolean {
  return (
    left.sessionId === right.sessionId &&
    (left.computerId ?? "") === (right.computerId ?? "") &&
    (left.computerName ?? "") === (right.computerName ?? "")
  );
}

function samePeers(left: readonly AgentMessagePeer[], right: readonly AgentMessagePeer[]): boolean {
  if (left.length !== right.length) return false;
  return left.every((peer, index) => samePeer(peer, right[index]!));
}

function withinContinuationWindow(previous: AgentMessageItem, current: AgentMessageItem): boolean {
  if (previous.timestampMs === null || current.timestampMs === null) return false;
  const delta = current.timestampMs - previous.timestampMs;
  return delta >= 0 && delta <= CONTINUATION_WINDOW_MS;
}

function loadedQuestionOf(
  index: AgentMessageIndex,
  item: AgentMessageItem
): AgentMessageItem | null {
  for (const key of item.answers) {
    const found = index.itemByKey.get(key);
    if (found) return found;
  }
  return null;
}

/**
 * Flattens `index.sections` into virtual rows.
 * - Prepends the older-history control row when `showOlder` is true.
 * - Skips any moment whose row already appears as an `answer` item in the drawer (UT-025).
 * - Hides the repeated header on consecutive same-writer/verb/peers messages within 4 min (UT-022).
 * - Attaches either a recorded question box or an inferred context line (UT-023), skipping both
 *   when the referenced message sits directly above in the same section.
 */
export function buildAgentMessageDrawerRows(
  index: AgentMessageIndex,
  showOlder: boolean
): readonly AgentMessageDrawerRow[] {
  const answerRows = new Set<TranscriptRowKey>();
  for (const section of index.sections) {
    for (const item of section.items) {
      if (item.source === "answer") answerRows.add(item.row);
    }
  }

  const rows: AgentMessageDrawerRow[] = [];
  if (showOlder) {
    rows.push({ kind: "older", key: OLDER_ROW_KEY });
  }

  const seenMoments = new Set<TranscriptRowKey>();
  for (const section of index.sections) {
    if (
      section.moment !== null &&
      !answerRows.has(section.moment.row) &&
      !seenMoments.has(section.moment.row)
    ) {
      seenMoments.add(section.moment.row);
      rows.push({
        kind: "moment",
        key: `moment:${section.moment.row}`,
        moment: section.moment,
      });
    }

    let previous: AgentMessageItem | null = null;
    const lastIndex = section.items.length - 1;
    for (let itemIndex = 0; itemIndex < section.items.length; itemIndex += 1) {
      const item = section.items[itemIndex]!;
      const recordedQuestion = loadedQuestionOf(index, item);
      const questionQuote: AgentMessageQuoteSpec | null =
        recordedQuestion !== null && recordedQuestion.key !== previous?.key
          ? { kind: "question", item: recordedQuestion }
          : null;

      const continues =
        previous !== null &&
        questionQuote === null &&
        previous.direction === item.direction &&
        previous.verb === item.verb &&
        samePeers(previous.peers, item.peers) &&
        withinContinuationWindow(previous, item);

      let quote: AgentMessageQuoteSpec | null = questionQuote;
      if (quote === null && item.answers.length === 0 && !continues) {
        const inferred = contextOf(index, item.key);
        if (inferred !== null && inferred.key !== previous?.key) {
          quote = { kind: "context", item: inferred };
        }
      }

      rows.push({
        kind: "item",
        key: item.key,
        item,
        continues,
        endsSection: itemIndex === lastIndex,
        quote,
      });
      previous = item;
    }
  }

  return rows;
}
