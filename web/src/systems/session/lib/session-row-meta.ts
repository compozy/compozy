import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_status";
// The session row metadata and accessible description.

import { formatAbsoluteTime } from "@compozy/ui";

import type { sessionBadgeSignal } from "./session-badge";
import { type SessionLaterDetails, sessionLaterSpoken } from "./session-later";
import { credentialAttentionLabel, maskedAttentionNote } from "./session-pending-interactions";
import { sessionAttentionReason, type SessionAttentionReason } from "./session-attention-reason";
import type { SessionPayload } from "../types";
import { quotaWaitSpoken, quotaWaitWord, sessionWaitsForQuota } from "./session-quota-wait";
import { sessionRowTool } from "./session-running";
import { sessionMovedTargetName } from "./session-move-state";
import { getSubagentOfDeletedSession } from "./session-subagent-summary";

export interface RowMeta {
  /** The meta line has something of its own to show. */
  visible: boolean;
  /** Attention words that never truncate. */
  attention: string[];
  /**
   * The words drawn on the line in place of the model: a session that needs you, or one that waits
   * for quota with its return time. The glyph already says every other state.
   */
  shown: string[];
  /** Why the daemon raised attention; its detail is the row's hover title. */
  reason: SessionAttentionReason | null;
  /** Secondary notes, the first to give way when the line is full. */
  notes: string[];
  /** The row's accessible description, in reading order. */
  spoken: string;
}

export function rowMeta(
  {
    session,
    agentLabel,
    runtime,
    signal,
    orphanedSubagent,
    remoteSubagentNote,
    archiveShelf = false,
    laterShelf = false,
    details,
    now = Date.now(),
  }: {
    /** What the row calls the agent; `agent_name` stays its id. */
    agentLabel?: string;
    session: SessionPayload;
    runtime: { label: string; next?: { label: string } } | null;
    signal: ReturnType<typeof sessionBadgeSignal>;
    orphanedSubagent: boolean;
    /** Names the parent of a subagent whose parent runs on another computer and has no row here. */
    remoteSubagentNote?: string;
    /** In the Archived list only a row that is not archived carries a note about it. */
    archiveShelf?: boolean;
    /** The Later list says that a row is in Later by itself; every other list says it on the row. */
    laterShelf?: boolean;
    details: SessionLaterDetails | null;
    /** The instant that the quota countdown reads (`useQuotaWaitClock`). */
    now?: number;
  },
  locale: Locale = getLocale()
): RowMeta {
  const attention: string[] = [];
  const waitsForQuota = sessionWaitsForQuota(session);
  const until = session.quota_wait?.until;
  // The mark carries the state; the word speaks up whenever the glyph is shared.
  if (waitsForQuota) attention.push(quotaWaitSpoken(until, now, locale));
  else if (signal.speaks)
    attention.push(credentialAttentionLabel(session, signal.label, locale) ?? signal.displayLabel);
  const reason = sessionAttentionReason(session, signal.label, locale);
  if (reason !== null && !session.attention_acknowledged) attention.push(reason.summary);
  const masked = maskedAttentionNote(session, signal.label, locale);
  if (masked !== null) attention.push(masked);
  const notes: string[] = [];
  const tool = sessionRowTool(session);
  if (tool) notes.push(tool);
  if (session.attention_acknowledged && reason) notes.push(reason.summary);
  if (orphanedSubagent) notes.push(getSubagentOfDeletedSession({}, { locale }));
  else if (remoteSubagentNote) notes.push(remoteSubagentNote);
  // A moved copy reads where it went, like the status line (session-machine-handoff S8).
  const movedTo = sessionMovedTargetName(session.computer_move);
  if (movedTo !== null)
    notes.push(m.session_status_moved_to_moved_to({ moved_to: movedTo }, { locale }));
  else if (archiveShelf) {
    if (session.archived_at === null) notes.push(m.session_status_not_archived({}, { locale }));
  } else if (session.archived_at !== null) notes.push(m.session_status_archived({}, { locale }));
  const later = sessionLaterSpoken(details, formatAbsoluteTime, locale);
  // The spoken details already open with "In Later", so this note is for the eye alone.
  const shownNotes =
    details !== null && !laterShelf ? [...notes, m.session_status_later({}, { locale })] : notes;
  const spoken = [
    runtime?.next
      ? m.session_status_label_next_message_label1(
          {
            label: runtime.label,
            label1: runtime.next.label,
          },
          { locale }
        )
      : runtime?.label,
    [agentLabel ?? session.agent_name, ...attention, ...notes].join(" · "),
    later ? `· ${later}` : null,
  ]
    .filter(Boolean)
    .join(" ");
  return {
    visible: true,
    attention,
    shown: waitsForQuota
      ? [quotaWaitWord(until, now, locale)]
      : signal.attention === "needs-you"
        ? attention
        : [],
    reason,
    notes: shownNotes,
    spoken,
  };
}
