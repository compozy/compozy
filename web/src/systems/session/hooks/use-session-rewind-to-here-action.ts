import { useLocale } from "@compozy/i18n/react";
import { useAuiState } from "@assistant-ui/react";
import { use } from "react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";

import { SessionRewindContext } from "../contexts/session-rewind-context-value";
import { formatMessageTimestamp } from "../lib/format-timestamp";
import { latestPartTimestampMs } from "../lib/message-part-timestamp";
import { userMessageAttachmentItems } from "../lib/session-attachment-items";
import { useSessionMessageActionGate } from "./use-session-message-action-gate";

/**
 * "Rewind to here" on a durable user message (`_uiux.md` S1):
 * - Available on durable user messages (including attachment-only messages with empty text)
 *   whenever a rewind dialog host is mounted and the session is not archived.
 * - Stays enabled while a turn or open approval/clarification is active so the operator can
 *   confirm **Stop and rewind**; disabled only while queued inputs exist or a rewind is in flight.
 */
export function useSessionRewindToHereAction() {
  const locale = useLocale();

  const computerId = useCurrentComputerId();
  const gate = useSessionMessageActionGate();
  const requestRewind = use(SessionRewindContext);
  const message = useAuiState(state => state.message);

  const text = message.content
    .flatMap(part => (part.type === "text" ? [part.text] : []))
    .join("\n")
    .trim();
  const attachments = userMessageAttachmentItems(
    message.content,
    message.metadata,
    gate.context?.workspaceId ?? "",
    gate.context?.sessionId ?? "",
    computerId,
    locale
  );

  const available =
    gate.durable && requestRewind !== null && gate.context?.sessionArchived !== true;
  const busy = gate.busyForRewind;

  const trigger = () => {
    if (!available || busy || !requestRewind) return;
    // Omit local checkpoint numbering on direct thread actions because paged transcripts may not
    // have the full prefix loaded; `/rewind` supplies the daemon's authoritative `checkpoint_index`.
    const timestampMs = latestPartTimestampMs(message.content);
    requestRewind({
      messageId: gate.messageId,
      createdAtLabel: timestampMs !== null ? formatMessageTimestamp(timestampMs, locale) : "",
      promptPreview: text,
      attachmentCount: attachments.length,
    });
  };

  return { available, busy, trigger };
}
