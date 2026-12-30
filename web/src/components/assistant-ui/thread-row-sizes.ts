// The row heights the transcript gives its virtualizer before it measures a row on screen: the
// height the row had the last time a transcript showed it at the same text layout, or an estimate.

import type { AgentMessageIndex } from "@/systems/session/lib/agent-message-types";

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

// By message object: a loaded transcript keeps its message objects while the reader is in another
// session, and drops them with its cache.
const measuredHeights = new WeakMap<object, { layout: string; height: number }>();

function rowLayoutKey(viewport: HTMLElement, marks: boolean): string {
  const base = textLayoutOf(viewport);
  return marks ? `${base}|marks` : base;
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
    marks?: boolean
  ) => void;
}

/**
 * The heights of one mounted transcript. A row keeps the height it was first given until the
 * virtualizer measures it: a new guess for a row above the reader (a resized pane, a second window
 * that measured it) would move the text in view, because no scroll correction covers it.
 */
export function createThreadRowSizes(): ThreadRowSizes {
  const given = new WeakMap<object, { height: number; laidOut: boolean; marks: boolean }>();
  return {
    estimate: (message, viewport, agentMessages = null) => {
      if (message === null || typeof message !== "object") return VIRTUAL_MESSAGE_ESTIMATE;
      const marks = agentMessages !== null;
      const known = given.get(message);
      // Before the width: the virtualizer asks for each unmeasured row on every render.
      if (known?.laidOut && known.marks === marks) return known.height;
      const laidOut = viewport !== null && viewport.clientWidth > 0;
      if (known && !laidOut && known.marks === marks) return known.height;
      const measured = laidOut ? measuredHeights.get(message) : undefined;
      const height =
        measured !== undefined && laidOut && measured.layout === rowLayoutKey(viewport, marks)
          ? measured.height
          : estimateMessageSize(
              message,
              laidOut ? layoutOf(viewport) : DEFAULT_TRANSCRIPT_LAYOUT,
              agentMessages
            );
      given.set(message, { height, laidOut, marks });
      return height;
    },
    measured: (message, viewport, height, marks = false) => {
      if (message === null || typeof message !== "object") return;
      if (viewport === null || viewport.clientWidth === 0) return;
      measuredHeights.set(message, { layout: rowLayoutKey(viewport, marks), height });
    },
  };
}
