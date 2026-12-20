// Per-message size estimates for the transcript virtualizer. Replaces the flat
// `144` that was duplicated across `session-thread.tsx` and the virtualizer hook
// with one shared fallback plus a per-row-kind estimate derived from the task-26
// row model: a message's height is approximated by folding its parts into rows
// (the same collapsed shape the reader sees for a settled turn) and summing each
// kind's typical rendered height. The virtualizer still measures real DOM heights
// once a row is on screen — these estimates only seed off-screen rows, so a closer
// guess reduces scroll drift on long, heterogeneous threads without pixel accuracy.

import { type Locale, getLocale } from "@compozy/i18n";
import {
  isImageMediaType,
  sessionAttachmentMediaType,
  userMessageHasAttachments,
  userMessageHasText,
} from "@/systems/session/lib/session-attachment-items";
import {
  SESSION_ATTACHMENT_FILE_HEIGHT,
  SESSION_ATTACHMENT_GALLERY_GAP,
  SESSION_ATTACHMENT_IMAGE_MAX_HEIGHT,
} from "@/systems/session/lib/session-attachment-geometry";

import { deriveSessionRows, type SessionRow } from "./session-timeline.logic";
import { CHANGED_FILES_VISIBLE_CAP } from "./session-timeline-changed-files";
import { approvalCount } from "./session-timeline-permissions";
import { componentCount } from "./session-timeline-components";
import { toTimelineParts } from "@/systems/session/lib/timeline-message-parts";

// Single source of truth for the virtualizer's fallback row estimate.
export const VIRTUAL_MESSAGE_ESTIMATE = 144;

// A right-aligned user prompt is typically one or two lines.
const USER_MESSAGE_ESTIMATE = 64;
const USER_MESSAGE_ATTACHMENT_ONLY_TEXT_ESTIMATE = 28;

// Vertical rhythm around an assistant message (`pt-1` + content-aware `pb-2`/`pb-4`).
const MESSAGE_VERTICAL_PADDING = 28;

// Typical rendered height (px) per SessionRow kind under the calm-surface
// grammar: a `.trow`/summary line ≈ 26px, a `.marker` ≈ 24px, the `.tmore`
// toggle and `.working` line ≈ 22px, the turn-fold rule ≈ 34px with its border
// gap. `work` is per visible tool row.
const ROW_KIND_ESTIMATE: Record<SessionRow["kind"], number> = {
  text: 88,
  reasoning: 26,
  data: 24,
  working: 22,
  work: 26,
  "live-tool": 26,
  "turn-fold": 34,
  "changed-files": 26,
  // A framed subagent card or a collapsed group header (min-h 46px + gap).
  subagents: 50,
  // The "Sent to" card: min-h 46px + gap (S3).
  "session-message": 50,
  // A component card: header, one or two sections, and the provenance footer.
  component: 200,
};

const estimateCache = new WeakMap<object, number>();

function rowEstimate(row: SessionRow): number {
  if (row.kind === "work") {
    // A collapsed run is a single summary line; open runs pay per row.
    if (row.summary && !row.expanded) {
      return ROW_KIND_ESTIMATE.work;
    }
    return (
      ROW_KIND_ESTIMATE.work * Math.max(1, row.entries.length) +
      (row.summary ? ROW_KIND_ESTIMATE.work : 0) +
      ROW_KIND_ESTIMATE.data * approvalCount(row.approvals) +
      ROW_KIND_ESTIMATE.component * componentCount(row.components)
    );
  }
  if (row.kind === "live-tool") {
    // One live line; a parallel row opened lists its in-flight calls.
    return ROW_KIND_ESTIMATE["live-tool"] * (row.expanded ? row.entries.length + 1 : 1);
  }
  // The collapsed roll-up is one line; each revealed file adds a bare mono line.
  if (row.kind === "changed-files") {
    const visibleLineCount =
      Math.min(row.files.length, CHANGED_FILES_VISIBLE_CAP) +
      (row.files.length > CHANGED_FILES_VISIBLE_CAP ? 1 : 0);
    return ROW_KIND_ESTIMATE["changed-files"] + (row.expanded ? visibleLineCount * 22 : 0);
  }
  return ROW_KIND_ESTIMATE[row.kind];
}

function userGalleryEstimate(content: unknown): number {
  if (!Array.isArray(content)) {
    return SESSION_ATTACHMENT_FILE_HEIGHT;
  }
  const hasImage = content.some(part => {
    const attachmentMediaType = sessionAttachmentMediaType(part);
    return attachmentMediaType !== null && isImageMediaType(attachmentMediaType);
  });
  return hasImage ? SESSION_ATTACHMENT_IMAGE_MAX_HEIGHT : SESSION_ATTACHMENT_FILE_HEIGHT;
}

function computeMessageEstimate(
  message: {
    role?: unknown;
    id?: string;
    content?: unknown;
  },
  locale: Locale = getLocale()
): number {
  if (message.role === "user") {
    if (!userMessageHasAttachments(message.content)) {
      return USER_MESSAGE_ESTIMATE;
    }
    const textHeight = userMessageHasText(message.content)
      ? USER_MESSAGE_ESTIMATE
      : USER_MESSAGE_ATTACHMENT_ONLY_TEXT_ESTIMATE;
    return userGalleryEstimate(message.content) + SESSION_ATTACHMENT_GALLERY_GAP + textHeight;
  }
  const parts = toTimelineParts(message);
  if (parts.length === 0) {
    return VIRTUAL_MESSAGE_ESTIMATE;
  }
  // Fold as settled (no active turn) so the estimate matches the collapsed shape a
  // settled assistant turn renders; the live turn is measured on screen anyway.
  const rows = deriveSessionRows(parts, { foldSettledTurns: true }, locale);
  const total = rows.reduce((sum, row) => sum + rowEstimate(row), MESSAGE_VERTICAL_PADDING);
  return Math.max(USER_MESSAGE_ESTIMATE, total);
}

export function estimateMessageSize(message: unknown, locale: Locale = getLocale()): number {
  if (message === null || typeof message !== "object") {
    return VIRTUAL_MESSAGE_ESTIMATE;
  }
  const cached = estimateCache.get(message);
  if (cached !== undefined) {
    return cached;
  }
  const size = computeMessageEstimate(
    message as { role?: unknown; id?: string; content?: unknown },
    locale
  );
  estimateCache.set(message, size);
  return size;
}
