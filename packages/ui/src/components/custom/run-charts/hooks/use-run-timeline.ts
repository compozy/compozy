import { useState, type FocusEvent, type KeyboardEvent, type MouseEvent } from "react";

import { useMeasure } from "../../../../hooks/use-measure";
import { hasKeyModifier } from "../../../../lib/key-modifier";
import {
  buildTimelineLayout,
  nextTimelineStop,
  timelineStops,
  type RunTimelineEdge,
  type RunTimelineLane,
  type RunTimelineSpan,
  type TimelineLayout,
  type TimelineStop,
} from "../run-timeline-model";
import type { RunChartRange, TimeScale } from "../shared/time-scale";

/** Used until the first measurement. */
const FALLBACK_W = 480;

export interface UseTimelineFrameOptions {
  lanes: readonly RunTimelineLane[];
  spans: readonly RunTimelineSpan[];
  edges: readonly RunTimelineEdge[];
  range: RunChartRange;
}

/**
 * The places of the items and the scale. They come from a hook of their own, so the compiler keeps
 * them while the clock moves.
 */
export function useTimelineFrame({ lanes, spans, edges, range }: UseTimelineFrameOptions) {
  const [measureRef, bounds] = useMeasure<HTMLDivElement>();
  const { from, to } = range;
  const layout = buildTimelineLayout(lanes, spans, edges, { from, to });
  const scale: TimeScale = { from, to, width: bounds.width || FALLBACK_W };
  return { measureRef, layout, scale };
}

export interface UseRunTimelineOptions {
  layout: TimelineLayout;
  /** The last moment before the clock position. Later items do not exist for the reader. */
  moment: number;
  onSelectSpan?: (id: string) => void;
  onSelectEdge?: (id: string) => void;
}

function stopIdOf(target: EventTarget): string | null {
  if (!(target instanceof Element)) return null;
  return target.closest("[data-stop]")?.getAttribute("data-stop") ?? null;
}

/** Pointer, focus and keys of the timeline. One listener on the plot serves every item. */
export function useRunTimeline({
  layout,
  moment,
  onSelectSpan,
  onSelectEdge,
}: UseRunTimelineOptions) {
  const [hovered, setHovered] = useState<string | null>(null);
  const [keyed, setKeyed] = useState<string | null>(null);
  const [focused, setFocused] = useState<string | null>(null);
  const stops = timelineStops(layout, moment);
  const known = (id: string | null) =>
    id !== null && stops.some(stop => stop.id === id) ? id : null;

  const focusStop = (plot: HTMLElement, stop: TimelineStop | undefined) => {
    if (!stop) return;
    setFocused(stop.id);
    const items = plot.querySelectorAll<HTMLElement>("[data-stop]");
    Array.from(items)
      .find(item => item.dataset.stop === stop.id)
      ?.focus();
  };

  return {
    shownId: known(hovered) ?? known(keyed),
    tabStopId: known(focused) ?? stops[0]?.id ?? null,
    plotProps: {
      onClick: (event: MouseEvent<HTMLElement>) => {
        const id = stopIdOf(event.target);
        if (id?.startsWith("span:")) onSelectSpan?.(id.slice(5));
        else if (id?.startsWith("edge:")) onSelectEdge?.(id.slice(5));
      },
      onMouseOver: (event: MouseEvent<HTMLElement>) => setHovered(stopIdOf(event.target)),
      onMouseLeave: () => setHovered(null),
      onFocus: (event: FocusEvent<HTMLElement>) => {
        const id = stopIdOf(event.target);
        setFocused(id);
        setKeyed(event.target.matches(":focus-visible") ? id : null);
      },
      onBlur: () => setKeyed(null),
      onKeyDown: (event: KeyboardEvent<HTMLElement>) => {
        const id = stopIdOf(event.target);
        if (id === null || hasKeyModifier(event)) return;
        if (event.key === "Escape" && keyed !== null) {
          event.stopPropagation();
          setKeyed(null);
          return;
        }
        const next = nextTimelineStop(stops, id, event.key);
        if (next) {
          event.preventDefault();
          focusStop(event.currentTarget, next);
        } else if (/^(Arrow|Home$|End$)/.test(event.key)) {
          event.preventDefault();
        }
      },
    },
  };
}
