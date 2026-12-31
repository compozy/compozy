// The row heights the transcript gives its virtualizer before it measures a row on screen: the
// height the row had the last time a transcript showed it at the same text layout, or an estimate.

import {
  transcriptRowKey,
  type AgentMessageIndex,
} from "@/systems/session/lib/agent-message-types";
import { toTimelineParts } from "@/systems/session/lib/timeline-message-parts";

import { assistantDataPartMarkRole } from "./session-agent-message-parts";
import {
  DEFAULT_TRANSCRIPT_LAYOUT,
  estimateMessageSize,
  type TranscriptLayout,
  VIRTUAL_MESSAGE_ESTIMATE,
} from "./timeline-row-estimates";

/** The appearance variables the shell writes on the root: text size, font, tracking. */
const USER_APPEARANCE_PREFIX = "--user-";
const USER_TEXT_SCALE = `${USER_APPEARANCE_PREFIX}text-scale`;

/**
 * What lays the transcript's text out: the viewport's width and the text appearance the shell
 * writes on the root element. A change in either reflows rows; a theme change does not.
 */
export function textLayoutOf(viewport: HTMLElement): string {
  const root = viewport.ownerDocument.documentElement.style;
  let layout = `${viewport.clientWidth}`;
  for (let index = 0; index < root.length; index += 1) {
    const name = root.item(index);
    if (!name.startsWith(USER_APPEARANCE_PREFIX)) continue;
    layout += `|${name}:${root.getPropertyValue(name)}`;
  }
  return layout;
}

function layoutOf(viewport: HTMLElement): TranscriptLayout {
  const root = viewport.ownerDocument.documentElement.style;
  return {
    width: viewport.clientWidth,
    textScale: Number(root.getPropertyValue(USER_TEXT_SCALE)) || 1,
  };
}

interface SizedMessage {
  id?: unknown;
  role?: unknown;
  content?: unknown;
}

function assistantPartsMarkState(
  message: SizedMessage,
  messageId: string,
  agentMessages: AgentMessageIndex
): string {
  const parts = toTimelineParts({ id: messageId, content: message.content });
  let partStates = "";
  for (let index = 0; index < parts.length; index += 1) {
    const part = parts[index];
    if (part.parentToolCallId || part.kind !== "data") continue;
    const role = assistantDataPartMarkRole(part, messageId, agentMessages);
    if (role !== null) partStates += `,${index}:${role}`;
  }
  return partStates === "" ? "marks" : `marks${partStates}`;
}

// The virtualizer asks for every unmeasured row on each render, and the index keeps its identity
// while plain text streams, so one classification serves all those reads.
const markStates = new WeakMap<AgentMessageIndex, WeakMap<object, string>>();

/**
 * The row's resolved mark/hidden state under `agentMessages`, including assistant-message data
 * parts. Loading older history can demote an anchor into a hidden row without replacing its
 * message object, so both caches key on this classification rather than a boolean flag.
 */
function rowMarkState(message: object, agentMessages: AgentMessageIndex | null): string {
  if (agentMessages === null) return "";
  if (agentMessages.markByAnchor.size === 0 && agentMessages.hidden.size === 0) return "marks";
  let states = markStates.get(agentMessages);
  if (states === undefined) {
    states = new WeakMap();
    markStates.set(agentMessages, states);
  }
  const known = states.get(message);
  if (known !== undefined) return known;
  const state = resolveRowMarkState(message as SizedMessage, agentMessages);
  states.set(message, state);
  return state;
}

function resolveRowMarkState(sized: SizedMessage, agentMessages: AgentMessageIndex): string {
  if (typeof sized.id !== "string" || sized.id === "") return "marks";
  const topKey = transcriptRowKey(sized.id, null);
  if (agentMessages.hidden.has(topKey)) return "hidden";
  if (agentMessages.markByAnchor.has(topKey)) return "anchor";
  if (sized.role === "user") return "marks";
  return assistantPartsMarkState(sized, sized.id, agentMessages);
}

// By message object: a loaded transcript keeps its message objects while the reader is in another
// session, and drops them with its cache.
const measuredHeights = new WeakMap<object, { layout: string; height: number }>();

function rowLayoutKey(viewport: HTMLElement, markState: string): string {
  const base = textLayoutOf(viewport);
  return markState === "" ? base : `${base}|row:${markState}`;
}

export interface ThreadRowSizes {
  /** `viewport` is `null` before the transcript mounts, and has no width while its pane is hidden. */
  estimate: (
    message: unknown,
    viewport: HTMLElement | null,
    agentMessages?: AgentMessageIndex | null
  ) => number;
  measured: (
    message: unknown,
    viewport: HTMLElement | null,
    height: number,
    agentMessages?: AgentMessageIndex | null
  ) => void;
}

/**
 * The heights of one mounted transcript. A row keeps the height it was first given until the
 * virtualizer measures it: a new guess for a row above the reader (a resized pane, a second window
 * that measured it) would move the text in view, because no scroll correction covers it.
 */
export function createThreadRowSizes(): ThreadRowSizes {
  const given = new WeakMap<object, { height: number; laidOut: boolean; markState: string }>();
  return {
    estimate: (message, viewport, agentMessages = null) => {
      if (message === null || typeof message !== "object") return VIRTUAL_MESSAGE_ESTIMATE;
      const markState = rowMarkState(message, agentMessages);
      const known = given.get(message);
      // Before the width: the virtualizer asks for each unmeasured row on every render.
      if (known?.laidOut && known.markState === markState) return known.height;
      const laidOut = viewport !== null && viewport.clientWidth > 0;
      if (known && !laidOut && known.markState === markState) return known.height;
      const measured = laidOut ? measuredHeights.get(message) : undefined;
      const height =
        measured !== undefined && laidOut && measured.layout === rowLayoutKey(viewport, markState)
          ? measured.height
          : estimateMessageSize(
              message,
              laidOut ? layoutOf(viewport) : DEFAULT_TRANSCRIPT_LAYOUT,
              agentMessages
            );
      given.set(message, { height, laidOut, markState });
      return height;
    },
    measured: (message, viewport, height, agentMessages = null) => {
      if (message === null || typeof message !== "object") return;
      if (viewport === null || viewport.clientWidth === 0) return;
      const markState = rowMarkState(message, agentMessages);
      measuredHeights.set(message, { layout: rowLayoutKey(viewport, markState), height });
    },
  };
}
