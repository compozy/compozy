import { PANEL_REPLAY_HANDLER, panelReplayArgs } from "../lib/panel-events";
import type { PanelBlock } from "../types";
import { usePanelBlockHost } from "./use-panel-block-host";
import { usePanelReplay } from "./use-panel-replay";

export interface PanelTimelineRange {
  from: number;
  to: number;
}

/** The axis: the block's `range`, else the bounds of its spans and marks. */
function timelineRange(block: PanelBlock): PanelTimelineRange | null {
  if (block.range && block.range.to > block.range.from) return block.range;
  const times = [
    ...(block.spans ?? []).flatMap(span => [span.from, span.to]),
    ...(block.marks ?? []).map(mark => mark.at),
  ].filter((value): value is number => typeof value === "number" && Number.isFinite(value));
  if (times.length === 0) return null;
  const from = Math.min(...times);
  const to = Math.max(...times);
  return to > from ? { from, to } : { from, to: from + 60_000 };
}

/** The Unix time in milliseconds at `ratio` of the axis. */
export function panelTimelineAt(range: PanelTimelineRange, ratio: number): number {
  return Math.round(range.from + (range.to - range.from) * ratio);
}

/**
 * The axis and the replay cursor of one `timeline` block. The cursor starts at the block's
 * `playhead`, else live. Each new position goes to the program as a `replay` event.
 */
export function usePanelTimeline(block: PanelBlock) {
  const { sendEvent } = usePanelBlockHost();
  const range = timelineRange(block);
  const initialRatio =
    range && typeof block.playhead === "number"
      ? (block.playhead - range.from) / (range.to - range.from)
      : 1;
  const replay = usePanelReplay((ratio, historicalJump) => {
    if (!range) return;
    const at = panelTimelineAt(range, ratio);
    sendEvent?.(PANEL_REPLAY_HANDLER, panelReplayArgs(block.id, at, ratio >= 1 && !historicalJump));
  }, initialRatio);
  return { range, initialRatio, replay };
}
