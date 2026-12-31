// Per-message height estimates for the transcript virtualizer. The virtualizer asks for every
// loaded message without a measurement, so an estimate reads the message once: it counts what the
// reader sees of a settled turn (its text, one line for the folded work, its cards) and never
// derives the rows or diffs an edit. The virtualizer still measures the real height once a row is
// on screen: a closer guess only keeps the scrollbar and the reading position still until then.

import {
  isImageMediaType,
  sessionAttachmentMediaType,
  userMessageHasAttachments,
} from "@/systems/session/lib/session-attachment-items";
import {
  SESSION_ATTACHMENT_FILE_HEIGHT,
  SESSION_ATTACHMENT_GALLERY_GAP,
  SESSION_ATTACHMENT_IMAGE_MAX_HEIGHT,
} from "@/systems/session/lib/session-attachment-geometry";
import { sessionComponentPart } from "@/systems/session/lib/component-part";
import {
  transcriptRowKey,
  type AgentMessageIndex,
} from "@/systems/session/lib/agent-message-types";
import type {
  SessionTimelineDataPart,
  SessionTimelinePart,
  SessionTimelineToolPart,
} from "@/systems/session/lib/session-timeline-parts";
import { toTimelineParts } from "@/systems/session/lib/timeline-message-parts";
import { resolveRegisteredToolName } from "@/systems/session/lib/tool-labels";

import { assistantDataPartMarkRole, managedSendToolCallIds } from "./session-agent-message-parts";

import { isAutomaticApproval } from "./session-timeline-permissions";
import { isSessionMessagePart } from "./session-timeline-session-messages";
import { isSubagentPart } from "./session-timeline-subagents";
import { MESSAGE_CLAMP_MAX_PX } from "./use-message-clamp";

/** The fallback for a message whose content says nothing about its height. */
export const VIRTUAL_MESSAGE_ESTIMATE = 144;

/** A standalone agent-message mark row: 36 px controls plus top inset and turn gap. */
export const AGENT_MESSAGE_MARK_ESTIMATE = 58;
const AGENT_MESSAGE_MARK_INLINE = 36;

/** What the height of a message depends on besides its content. */
export interface TranscriptLayout {
  /** The width of the transcript viewport in pixels. */
  width: number;
  /** The reader's text size (Appearance), 1 by default. */
  textScale: number;
}

export const DEFAULT_TRANSCRIPT_LAYOUT: TranscriptLayout = { width: 1_024, textScale: 1 };

// The message type: 14px at 1.6, about 7px for an average character. Code is 13px at 1.5.
const TEXT_LINE = 22.4;
const TEXT_CHARACTER = 7;
const CODE_LINE = 19.5;
// The margins, padding and caption around the lines of a code block.
const CODE_BLOCK_CHROME = 84;
const PARAGRAPH_GAP = 14;
const MIN_LINE_LENGTH = 16;
/** A longer text is estimated from this much of it: enough for its line length and structure. */
const TEXT_SAMPLE_LENGTH = 4_096;

const COLUMN_INSET = 64;
const ROW_GAP = 7;
// The turn gap, the top inset and the actions line of a message.
const ASSISTANT_CHROME = 46;
const USER_CHROME = 49;
const USER_BUBBLE_SHARE = 0.8;
const USER_BUBBLE_PADDING = { inline: 28, block: 16 };
const CLAMP_TOGGLE = 19;

// One line of the calm transcript: a tool, a thought or their summary; a marker or a receipt; the
// "Worked for" line of a settled turn.
const WORK_LINE = 26;
const MARKER_LINE = 24;
const TURN_FOLD = 34;
// A subagent or a "Sent to" card, and a component card with its sections.
const COMPACT_CARD = 50;
const COMPONENT_CARD = 200;

const MARKDOWN_BLOCK = /^\s*(?:[-*+] |\d+[.)] |#{1,6} |>|\|)/u;

/** The height of markdown in a column. `authored` text keeps its own line breaks. */
function textHeight(text: string, columnWidth: number, scale: number, authored = false): number {
  const sample = text.slice(0, TEXT_SAMPLE_LENGTH);
  const lineLength = Math.max(MIN_LINE_LENGTH, columnWidth / (TEXT_CHARACTER * scale));
  let height = 0;
  let paragraph = 0;
  let inCode = false;
  const endParagraph = () => {
    height += Math.ceil(paragraph / lineLength) * TEXT_LINE * scale;
    paragraph = 0;
  };
  for (const line of sample.split("\n")) {
    const content = line.trim();
    if (content.startsWith("```")) {
      endParagraph();
      if (!inCode) height += CODE_BLOCK_CHROME;
      inCode = !inCode;
    } else if (inCode) {
      height += CODE_LINE * scale;
    } else if (content === "") {
      if (paragraph > 0) height += PARAGRAPH_GAP;
      endParagraph();
    } else {
      if (authored || MARKDOWN_BLOCK.test(line)) endParagraph();
      paragraph += content.length + 1;
    }
  }
  endParagraph();
  return sample.length === 0 ? 0 : height * (text.length / sample.length);
}

function galleryHeight(content: unknown): number {
  if (!userMessageHasAttachments(content)) return 0;
  const hasImage =
    Array.isArray(content) &&
    content.some(part => {
      const mediaType = sessionAttachmentMediaType(part);
      return mediaType !== null && isImageMediaType(mediaType);
    });
  return (
    (hasImage ? SESSION_ATTACHMENT_IMAGE_MAX_HEIGHT : SESSION_ATTACHMENT_FILE_HEIGHT) +
    SESSION_ATTACHMENT_GALLERY_GAP
  );
}

interface EstimatedMessage {
  role?: unknown;
  id?: string;
  content?: unknown;
}

/** A prompt: its attachments, and a bubble that clamps a long text behind "Show more". */
function userMessageHeight(message: EstimatedMessage, layout: TranscriptLayout): number {
  let text = "";
  for (const part of toTimelineParts(message)) if (part.kind === "text") text += part.text;
  const height = USER_CHROME + galleryHeight(message.content);
  if (text.trim() === "") return height;
  const columnWidth =
    (layout.width - COLUMN_INSET) * USER_BUBBLE_SHARE - USER_BUBBLE_PADDING.inline;
  const body = textHeight(text, columnWidth, layout.textScale, true) + USER_BUBBLE_PADDING.block;
  return height + (body > MESSAGE_CLAMP_MAX_PX ? MESSAGE_CLAMP_MAX_PX + CLAMP_TOGGLE : body);
}

function changesFile(tool: SessionTimelineToolPart): boolean {
  if (tool.isError || tool.status !== "settled") return false;
  const name = resolveRegisteredToolName(tool.toolName);
  return name === "Edit" || name === "Write";
}

/** What a card or a marker adds beside the work. Most events are status that draws nothing. */
function standingPartHeight(part: SessionTimelineDataPart): number {
  const component = sessionComponentPart(part.name, part.data);
  if (component !== null) return component.origin === "tool" ? COMPONENT_CARD : 0;
  if (part.name === "data-compozy-event") return 0;
  return isSessionMessagePart(part) ? COMPACT_CARD : MARKER_LINE;
}

/** The one line of a thought, a call, a receipt or a subagent before an answer folds them all. */
function workPartHeight(part: SessionTimelinePart): number | null {
  if (part.kind === "tool") return WORK_LINE;
  if (part.kind === "reasoning") return part.text.trim() === "" ? 0 : WORK_LINE;
  if (part.kind !== "data") return null;
  if (part.name === "data-compozy-permission") return isAutomaticApproval(part) ? 0 : MARKER_LINE;
  return isSubagentPart(part) ? COMPACT_CARD : null;
}

/**
 * A settled turn: its prose and cards stay in view. An answer folds the work above it to one line;
 * without an answer, each kind of work is one line (a run of calls is one summary).
 */
function assistantMessageHeight(
  message: EstimatedMessage,
  layout: TranscriptLayout,
  agentMessages?: AgentMessageIndex | null
): number {
  const parts = toTimelineParts(message);
  if (parts.length === 0) return VIRTUAL_MESSAGE_ESTIMATE;
  const messageId = typeof message.id === "string" ? message.id : null;
  const managedSends =
    agentMessages && messageId ? managedSendToolCallIds(parts, messageId, agentMessages) : null;
  const columnWidth = layout.width - COLUMN_INSET;
  const work = new Set<number>();
  let height = ASSISTANT_CHROME;
  let prose = "";
  let changedFiles = false;
  let hasOtherDrawn = false;
  let hiddenCount = 0;
  let anchorCount = 0;
  const endProse = () => {
    if (prose.trim() !== "") {
      hasOtherDrawn = true;
      height += textHeight(prose, columnWidth, layout.textScale) + ROW_GAP;
    }
    prose = "";
  };
  for (const part of parts) {
    // The work of a provider-native subagent is inside its card.
    if (part.parentToolCallId) continue;
    if (part.kind === "tool" && managedSends?.has(part.toolCallId)) continue;
    if (part.kind === "text") {
      // One reply arrives in many parts: they are one text until something is drawn between them.
      prose += part.text;
      continue;
    }
    if (part.kind === "data" && agentMessages && messageId) {
      const role = assistantDataPartMarkRole(part, messageId, agentMessages);
      if (role === "hidden") {
        hiddenCount += 1;
        continue;
      }
      if (role === "anchor") {
        endProse();
        anchorCount += 1;
        continue;
      }
    }
    const line = workPartHeight(part);
    const drawn = line ?? (part.kind === "data" ? standingPartHeight(part) : 0);
    if (drawn === 0) continue;
    hasOtherDrawn = true;
    endProse();
    if (line === null) height += drawn + ROW_GAP;
    else work.add(line);
    if (part.kind === "tool" && changesFile(part)) changedFiles = true;
  }
  const answered = prose.trim() !== "";
  endProse();
  if (agentMessages && !hasOtherDrawn && !changedFiles) {
    if (anchorCount === 0 && hiddenCount > 0) return 0;
    if (anchorCount > 0) return anchorCount * AGENT_MESSAGE_MARK_ESTIMATE;
  }
  if (anchorCount > 0) height += anchorCount * (AGENT_MESSAGE_MARK_INLINE + ROW_GAP);
  if (answered && work.size > 0) height += TURN_FOLD + ROW_GAP;
  if (!answered) for (const line of work) height += line + ROW_GAP;
  return height + (changedFiles ? WORK_LINE + ROW_GAP : 0);
}

export function estimateMessageSize(
  message: unknown,
  layout: TranscriptLayout = DEFAULT_TRANSCRIPT_LAYOUT,
  agentMessages?: AgentMessageIndex | null
): number {
  if (message === null || typeof message !== "object") return VIRTUAL_MESSAGE_ESTIMATE;
  const estimated = message as EstimatedMessage;
  if (agentMessages && typeof estimated.id === "string") {
    const topKey = transcriptRowKey(estimated.id, null);
    if (agentMessages.hidden.has(topKey)) return 0;
    if (agentMessages.markByAnchor.has(topKey)) return AGENT_MESSAGE_MARK_ESTIMATE;
  }
  const height =
    estimated.role === "user"
      ? userMessageHeight(estimated, layout)
      : assistantMessageHeight(estimated, layout, agentMessages);
  return Math.round(height);
}
