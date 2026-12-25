import {
  isAgentEventPayload,
  isCompactionItemData,
  type TranscriptEntry,
} from "@compozy/client-core";

import type { TranscriptMessage, TranscriptMessagePart } from "@/data/sessions";

/** Tokens in the agent's context, and the most that it holds. */
export interface ContextReading {
  used: number;
  size: number;
}

/** A usage report, "cleared" after a compaction, or null for any other part. */
function reading(part: TranscriptMessagePart): ContextReading | "cleared" | null {
  // A subagent reports the use of its own context.
  if (part.parentToolCallId) return null;
  if (part.type === "data-compozy-compaction" && isCompactionItemData(part.data)) {
    return part.data.status === "completed" ? "cleared" : null;
  }
  if (part.type !== "data-compozy-event" || !isAgentEventPayload(part.data)) return null;
  const { context_used: used, context_size: size } = part.data.usage ?? {};
  if (used === undefined || size === undefined || used < 0 || size <= 0) return null;
  return { used, size };
}

/**
 * How full the agent's context is, from its last report in the loaded transcript. Null when there
 * is no report, or when the conversation was compacted after it.
 */
export function contextReading(
  entries: readonly TranscriptEntry<TranscriptMessage>[]
): ContextReading | null {
  for (let row = entries.length - 1; row >= 0; row -= 1) {
    const { parts } = entries[row]!.message;
    for (let index = parts.length - 1; index >= 0; index -= 1) {
      const value = reading(parts[index]!);
      if (value !== null) return value === "cleared" ? null : value;
    }
  }
  return null;
}

/** The same report as a percent, for the composer. */
export function contextPercent(
  entries: readonly TranscriptEntry<TranscriptMessage>[]
): number | null {
  const last = contextReading(entries);
  return last && Math.min(100, Math.round((last.used / last.size) * 100));
}
