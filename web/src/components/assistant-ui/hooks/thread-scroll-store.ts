import { createStoreLogic } from "@xstate/store";

import { isOperatorPrompt } from "@/systems/session/lib/session-message-payload";

import {
  consumeSnapToEnd,
  INITIAL_SCROLL_OWNERSHIP,
  type ScrollOwnershipState,
  scrollOwnershipTransition,
  type TimelineScrollMode,
} from "../timeline-scroll-anchoring";

/** A reading position captured before the list changes above it (older history, released pages). */
export interface ThreadHistoryAnchor {
  messageId: string;
  offsetTop: number;
  previousCount: number;
}

export interface ThreadScrollMessage {
  id?: string;
  role?: string;
  metadata?: unknown;
}

// Only inspect the suffix after the previous tail. A page can prepend older
// prompts in the same commit as a send. A replaced window has no known boundary.
function appendedPromptId(messages: readonly ThreadScrollMessage[], lastMessageId: string | null) {
  if (!lastMessageId) return null;
  let promptId: string | null = null;
  for (let index = messages.length - 1; index >= 0; index -= 1) {
    const message = messages[index]!;
    if (message.id === lastMessageId) return promptId;
    if (promptId === null && message.role === "user" && isOperatorPrompt(message.metadata)) {
      promptId = message.id ?? null;
    }
  }
  return null;
}

interface ThreadScrollState {
  anchorMessageId: string | null;
  firstMessageId: string | null;
  /** Measured overlap of the composer over the scroller (0 in the stacked layout), never assumed. */
  composerOverlayHeight: number;
  historyAnchor: ThreadHistoryAnchor | null;
  /**
   * An upward gesture's intent: the reader is leaving the end, so the bottom
   * band does not re-arm following until a downward gesture (or the pill).
   * Positions cannot decide it: engines move the viewport before the gesture
   * event runs, and layout compensation moves it with no reader at all.
   */
  leavingEnd: boolean;
  lastMessageId: string | null;
  ownership: ScrollOwnershipState;
  programmaticScrollTop: number | null;
  showScrollToBottom: boolean;
  /** Increments on every snap request so the controller applies each one exactly once. */
  snapGeneration: number;
}

/** A page can land or be released while a sent prompt still owns the viewport. */
export function anchoredPromptIndex(
  state: Pick<ThreadScrollState, "anchorMessageId">,
  messages: readonly ThreadScrollMessage[]
): number | null {
  if (state.anchorMessageId === null) return null;
  for (let index = messages.length - 1; index >= 0; index -= 1) {
    if (messages[index]?.id === state.anchorMessageId) return index;
  }
  return null;
}

type ThreadScrollEvents = {
  /** The anchored reply outgrew its reserved space: following takes over. */
  anchorOutgrown: Record<never, never>;
  composerHeightObserved: { overlayHeight: number };
  /** A fold/group/changed-files disclosure toggled: hold end-maintenance for two frames. */
  disclosureToggled: Record<never, never>;
  /** The content or the viewport changed size with no scroll: only the pill follows it. */
  endDistanceObserved: { awayFromEnd: boolean };
  frameElapsed: Record<never, never>;
  historyAnchorApplied: Record<never, never>;
  historyPageRequested: ThreadHistoryAnchor;
  /** A wheel / touch / pointer / navigation-key gesture: the only input that detaches following. */
  manualNavigationObserved: { awayFromEnd: boolean; direction: "up" | "down" };
  messagesCommitted: { messages: readonly ThreadScrollMessage[] };
  /** Find/trail jump: the reader takes the viewport before the landing scroll (free mode). */
  navigationJumpRequested: Record<never, never>;
  programmaticScrollApplied: { scrollTop: number };
  scrollObserved: { atEnd: boolean; scrollTop: number };
  scrollToEndRequested: Record<never, never>;
  snapApplied: Record<never, never>;
  /** A steer was sent; while the turn streams the viewport snaps to the end (US-024.EC-3). */
  steerRequested: { streaming: boolean };
};

/** The mode as the viewport reads it; the reducer owns the transitions (ADR-007). */
export function threadScrollMode(state: Pick<ThreadScrollState, "ownership">): TimelineScrollMode {
  return state.ownership.mode;
}

export const threadScrollLogic = createStoreLogic<ThreadScrollState, ThreadScrollEvents>({
  context: {
    anchorMessageId: null,
    firstMessageId: null,
    composerOverlayHeight: 0,
    historyAnchor: null,
    leavingEnd: false,
    lastMessageId: null,
    ownership: INITIAL_SCROLL_OWNERSHIP,
    programmaticScrollTop: null,
    showScrollToBottom: false,
    snapGeneration: 0,
  },
  on: {
    anchorOutgrown: context => ({
      ...context,
      anchorMessageId: null,
      ownership: scrollOwnershipTransition(context.ownership, { type: "anchor-outgrown" }),
    }),
    composerHeightObserved: (context, event) =>
      context.composerOverlayHeight === event.overlayHeight
        ? context
        : { ...context, composerOverlayHeight: event.overlayHeight },
    disclosureToggled: context => ({
      ...context,
      ownership: scrollOwnershipTransition(context.ownership, { type: "fold-toggled" }),
    }),
    endDistanceObserved: (context, event) =>
      context.ownership.mode !== "free-scrolling" ||
      context.showScrollToBottom === event.awayFromEnd
        ? context
        : { ...context, showScrollToBottom: event.awayFromEnd },
    frameElapsed: context => {
      const ownership = scrollOwnershipTransition(context.ownership, { type: "frame" });
      return ownership === context.ownership ? context : { ...context, ownership };
    },
    historyPageRequested: (context, { messageId, offsetTop, previousCount }) => ({
      ...context,
      historyAnchor: { messageId, offsetTop, previousCount },
    }),
    historyAnchorApplied: context => ({
      ...context,
      historyAnchor: null,
    }),
    scrollToEndRequested: context => ({
      ...context,
      anchorMessageId: null,
      leavingEnd: false,
      ownership: scrollOwnershipTransition(context.ownership, { type: "jump-to-latest" }),
      showScrollToBottom: false,
    }),
    manualNavigationObserved: (context, event) => {
      const ownership = scrollOwnershipTransition(context.ownership, {
        type: "user-scroll",
        direction: event.direction,
        atEnd: !event.awayFromEnd,
      });
      return {
        ...context,
        anchorMessageId: ownership.mode === "anchoring-new-turn" ? context.anchorMessageId : null,
        historyAnchor: null,
        leavingEnd: event.direction === "up",
        ownership,
        programmaticScrollTop: null,
        // Following returns to the end on its own: it never offers the pill.
        showScrollToBottom: ownership.mode !== "following-end" && event.awayFromEnd,
      };
    },
    scrollObserved: (context, event) => {
      if (
        context.programmaticScrollTop !== null &&
        Math.abs(event.scrollTop - context.programmaticScrollTop) <= 1
      ) {
        return { ...context, programmaticScrollTop: null };
      }
      // A reader who took the viewport heading up keeps it while crossing the
      // bottom band; following re-arms after a downward gesture or the pill.
      if (event.atEnd && !(context.leavingEnd && context.ownership.mode === "free-scrolling")) {
        return {
          ...context,
          anchorMessageId: null,
          leavingEnd: false,
          ownership: scrollOwnershipTransition(context.ownership, { type: "reached-end" }),
          programmaticScrollTop: null,
          showScrollToBottom: false,
        };
      }
      // No gesture behind this scroll, or a reader still inside the band:
      // layout moved the viewport (measured rows replacing their estimates, a
      // clamp, the virtualizer's own compensation). Only a gesture hands the
      // viewport to the reader, so the owner keeps it; while following, the
      // controller re-pins the end.
      return {
        ...context,
        programmaticScrollTop: null,
        showScrollToBottom:
          context.ownership.mode === "free-scrolling" ? !event.atEnd : context.showScrollToBottom,
      };
    },
    messagesCommitted: (context, event) => {
      const firstMessageId = event.messages[0]?.id ?? null;
      const lastMessageId = event.messages.at(-1)?.id ?? null;
      if (lastMessageId === context.lastMessageId && firstMessageId === context.firstMessageId) {
        return context;
      }
      const anchorMessageId = appendedPromptId(event.messages, context.lastMessageId);
      if (anchorMessageId === null) return { ...context, firstMessageId, lastMessageId };
      return {
        ...context,
        anchorMessageId,
        firstMessageId,
        historyAnchor: null,
        lastMessageId,
        leavingEnd: false,
        ownership: scrollOwnershipTransition(context.ownership, { type: "new-turn" }),
        showScrollToBottom: false,
      };
    },
    navigationJumpRequested: context => ({
      ...context,
      anchorMessageId: null,
      leavingEnd: false,
      historyAnchor: null,
      ownership: scrollOwnershipTransition(context.ownership, {
        type: "user-scroll",
        direction: "up",
        atEnd: false,
      }),
      programmaticScrollTop: null,
      showScrollToBottom: true,
    }),
    programmaticScrollApplied: (context, event) => ({
      ...context,
      programmaticScrollTop: event.scrollTop,
    }),
    snapApplied: context => ({
      ...context,
      ownership: consumeSnapToEnd(context.ownership),
    }),
    steerRequested: (context, event) => {
      const ownership = scrollOwnershipTransition(context.ownership, {
        type: "steer",
        streaming: event.streaming,
      });
      return {
        ...context,
        anchorMessageId: ownership.mode === "anchoring-new-turn" ? context.anchorMessageId : null,
        ownership,
        showScrollToBottom: ownership.mode === "following-end" ? false : context.showScrollToBottom,
        snapGeneration: ownership.snapToEnd ? context.snapGeneration + 1 : context.snapGeneration,
      };
    },
  },
});
