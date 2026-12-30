import type { AgentMessageDrawerRow } from "../agent-message-rows";
import { restoreMountedPrependAnchor, type PrependAnchor } from "./agent-message-list-dom";

export interface PendingPrependAnchor extends PrependAnchor {
  passes: number;
}

/**
 * Reading position owned outside the remounted drawer body so resizing across the inline/overlay
 * breakpoint preserves scroll position, consumed jump sequence, and live-follow state.
 */
export interface AgentMessageListReadingPosition {
  /** Identity token of the mounted list instance currently owning writes. */
  owner: object;
  /** Latest `target.seq` whose intentional jump has already been consumed. */
  jumpedSeq: number | null;
  /** First visible bubble and its pixel offset from the viewport top. */
  anchor: PrependAnchor | null;
  /** Whether the reader was within the live-follow band at the end of the list. */
  atEnd: boolean;
  /** Last middle-of-screen item key reported through `onView`. */
  reportedViewKey: string | null;
}

export interface LocalReadingState {
  owner: object;
  jumpedSeq: number | null;
  anchor: PrependAnchor | null;
  atEnd: boolean;
}

export interface AnchorVirtualizerHandle {
  measurementsCache: readonly { start: number }[];
  getOffsetForIndex: (
    index: number,
    align?: "auto" | "start" | "center" | "end"
  ) => readonly [number, string] | undefined;
  scrollToOffset: (
    toOffset: number,
    options?: { align?: "auto" | "start" | "center" | "end" }
  ) => void;
  scrollToIndex: (index: number, options?: { align?: "auto" | "start" | "center" | "end" }) => void;
}

export interface MountReadingRestoreResult {
  reportedViewKey: string | null;
  pendingAnchor: PendingPrependAnchor | null;
  pendingEndPasses: number;
}

export function commitReadingPosition(
  ref: { current: AgentMessageListReadingPosition | null } | undefined,
  local: LocalReadingState,
  reportedViewKey: string | null,
  claim = false
): void {
  if (!ref) return;
  const current = ref.current;
  if (!claim && current !== null && current.owner !== local.owner) return;
  ref.current = {
    owner: local.owner,
    jumpedSeq: local.jumpedSeq,
    anchor: local.anchor,
    atEnd: local.atEnd,
    reportedViewKey,
  };
}

/**
 * Restores `anchor` inside `viewport`, either adjusting immediately when its bubble is mounted or
 * scrolling the virtualizer to its estimated offset so follow-up settle passes lock the exact pixel.
 */
export function restoreAnchorInViewport(
  viewport: HTMLElement | null,
  content: HTMLElement | null,
  virtualizer: AnchorVirtualizerHandle,
  anchor: PrependAnchor,
  anchorIndex: number,
  runProgrammatic: (action: () => void) => void
): PendingPrependAnchor | null {
  const immediate = restoreMountedPrependAnchor(viewport, content, anchor, runProgrammatic);
  if (immediate === "settled") return null;
  if (immediate === "adjusted") return { ...anchor, passes: 1 };

  const anchorStart =
    virtualizer.measurementsCache[anchorIndex]?.start ??
    virtualizer.getOffsetForIndex(anchorIndex, "start")?.[0];
  if (anchorStart !== undefined) {
    const desiredTop = Math.max(0, anchorStart - anchor.offsetTop);
    runProgrammatic(() => {
      virtualizer.scrollToOffset(desiredTop, { align: "start" });
      if (viewport) {
        viewport.scrollTop = desiredTop;
        viewport.dispatchEvent(new Event("scroll"));
      }
    });
  } else {
    runProgrammatic(() => {
      virtualizer.scrollToIndex(anchorIndex, { align: "start" });
    });
  }
  return { ...anchor, passes: 0 };
}

/** Scrolls the virtualized drawer viewport to the bottom edge for live-follow or end restore. */
export function scrollViewportToEnd(
  viewport: HTMLElement,
  virtualizer: AnchorVirtualizerHandle,
  lastIndex: number,
  virtualTotalSize: number,
  runProgrammatic: (action: () => void) => void
): void {
  const targetTop = Math.max(
    0,
    Math.max(viewport.scrollHeight, virtualTotalSize) - viewport.clientHeight
  );
  runProgrammatic(() => {
    if (lastIndex >= 0) {
      virtualizer.scrollToIndex(lastIndex, { align: "end" });
    }
    viewport.scrollTop = targetTop;
    viewport.dispatchEvent(new Event("scroll"));
  });
}

/**
 * Restores a host-owned reading position into `local` on body remount when `targetSeq` matches
 * the already consumed jump sequence; returns `null` when a normal initial/new jump should run.
 */
export function restoreReadingPositionOnMount(options: {
  saved: AgentMessageListReadingPosition | null;
  local: LocalReadingState;
  targetSeq: number;
  rows: readonly AgentMessageDrawerRow[];
  viewport: HTMLElement | null;
  content: HTMLElement | null;
  virtualizer: AnchorVirtualizerHandle;
  virtualTotalSize: number;
  maxSettlePasses: number;
  runProgrammatic: (action: () => void) => void;
}): MountReadingRestoreResult | null {
  const { saved, local, targetSeq, rows, viewport, content, virtualizer, virtualTotalSize } =
    options;
  if (!saved || saved.jumpedSeq !== targetSeq) return null;

  if (!viewport) {
    local.jumpedSeq = saved.jumpedSeq;
    local.anchor = saved.anchor;
    local.atEnd = saved.atEnd;
    return { reportedViewKey: saved.reportedViewKey, pendingAnchor: null, pendingEndPasses: 0 };
  }

  if (saved.atEnd) {
    local.jumpedSeq = saved.jumpedSeq;
    local.anchor = saved.anchor;
    local.atEnd = true;
    scrollViewportToEnd(
      viewport,
      virtualizer,
      rows.length - 1,
      virtualTotalSize,
      options.runProgrammatic
    );
    return {
      reportedViewKey: saved.reportedViewKey,
      pendingAnchor: null,
      pendingEndPasses: options.maxSettlePasses,
    };
  }

  if (!saved.anchor) {
    local.jumpedSeq = saved.jumpedSeq;
    local.anchor = null;
    local.atEnd = false;
    return { reportedViewKey: saved.reportedViewKey, pendingAnchor: null, pendingEndPasses: 0 };
  }

  const anchorIndex = rows.findIndex(
    row => row.kind === "item" && row.key === saved.anchor?.itemKey
  );
  if (anchorIndex < 0) return null;

  local.jumpedSeq = saved.jumpedSeq;
  local.anchor = saved.anchor;
  local.atEnd = false;
  const pendingAnchor = restoreAnchorInViewport(
    viewport,
    content,
    virtualizer,
    saved.anchor,
    anchorIndex,
    options.runProgrammatic
  );
  return { reportedViewKey: saved.reportedViewKey, pendingAnchor, pendingEndPasses: 0 };
}
