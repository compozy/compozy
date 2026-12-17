import { useAuiState } from "@assistant-ui/react";
import { use } from "react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";

import { SessionRewindContext } from "../contexts/session-rewind-context-value";
import { formatMessageTimestamp } from "../lib/format-timestamp";
import { userMessageAttachmentItems } from "../lib/session-attachment-items";
import { useSessionMessageActionGate } from "./use-session-message-action-gate";

function latestPartTimestampMs(content: unknown): number | null {
  if (!Array.isArray(content)) return null;
  let latest: number | null = null;
  for (const part of content) {
    if (typeof part !== "object" || part === null) continue;
    const record = part as Record<string, unknown>;
    const own = typeof record.timestamp === "string" ? record.timestamp : undefined;
    const nested =
      typeof record.data === "object" &&
      record.data !== null &&
      typeof (record.data as Record<string, unknown>).timestamp === "string"
        ? ((record.data as Record<string, unknown>).timestamp as string)
        : undefined;
    const raw = own ?? nested;
    if (!raw) continue;
    const parsed = Date.parse(raw);
    if (!Number.isNaN(parsed) && (latest === null || parsed > latest)) {
      latest = parsed;
    }
  }
  return latest;
}

/**
 * "Rewind to here" on a durable user message (`_uiux.md` S1):
 * - Available on durable user messages (including attachment-only messages with empty text)
 *   whenever a rewind dialog host is mounted and the session is not archived.
 * - Stays enabled while a turn or open approval/clarification is active so the operator can
 *   confirm **Stop and rewind**; disabled only while queued inputs exist or a rewind is in flight.
 */
export function useSessionRewindToHereAction() {
  const computerId = useCurrentComputerId();
  const gate = useSessionMessageActionGate();
  const requestRewind = use(SessionRewindContext);
  const message = useAuiState(state => state.message);
  const threadMessages = useAuiState(state => state.thread.messages);

  const text = message.content
    .flatMap(part => (part.type === "text" ? [part.text] : []))
    .join("\n")
    .trim();
  const attachments = userMessageAttachmentItems(
    message.content,
    message.metadata,
    gate.context?.workspaceId ?? "",
    gate.context?.sessionId ?? "",
    computerId
  );

  const available =
    gate.durable && requestRewind !== null && gate.context?.sessionArchived !== true;
  const busy = gate.busyForRewind;

  const trigger = () => {
    if (!available || busy || !requestRewind) return;
    let checkpointIndex: number | undefined;
    if (gate.context) {
      let count = 0;
      for (const item of threadMessages) {
        if (item.role === "user" && gate.context.durableMessageIds.has(item.id)) {
          count += 1;
          if (item.id === gate.messageId) {
            checkpointIndex = count;
            break;
          }
        }
      }
    }
    const timestampMs = latestPartTimestampMs(message.content);
    requestRewind({
      messageId: gate.messageId,
      ...(checkpointIndex !== undefined ? { checkpointIndex } : {}),
      createdAtLabel: timestampMs !== null ? formatMessageTimestamp(timestampMs) : "",
      promptPreview: text,
      attachmentCount: attachments.length,
    });
  };

  return { available, busy, trigger };
}
