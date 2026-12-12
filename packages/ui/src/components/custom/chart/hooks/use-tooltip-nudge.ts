import { useEffectEvent, useLayoutEffect, useRef } from "react";

import { computeTooltipNudge } from "../chart-geometry";

/**
 * Keeps the chart tooltip inside the chart root. The nudge is written to the
 * `--chart-tip-nudge` custom property on the tooltip node, so measuring never re-renders.
 */
export function useTooltipNudge(options: {
  active: boolean;
  xPercent: number;
  flip: boolean;
  tagged: boolean;
}) {
  const { active, xPercent, flip, tagged } = options;
  const rootRef = useRef<HTMLDivElement>(null);
  const plotRef = useRef<HTMLDivElement>(null);
  const tipRef = useRef<HTMLDivElement>(null);

  const measure = useEffectEvent(() => {
    const root = rootRef.current;
    const plot = plotRef.current;
    const tip = tipRef.current;
    if (!root || !plot || !tip || !active) return;
    const nudge = computeTooltipNudge({
      rootRect: root.getBoundingClientRect(),
      plotRect: plot.getBoundingClientRect(),
      tipWidth: tip.offsetWidth,
      xPercent,
      flip,
      gap: tagged ? 8 : 14,
      margin: tagged ? 0 : 4,
    });
    tip.style.setProperty("--chart-tip-nudge", `${nudge}px`);
  });

  useLayoutEffect(() => {
    measure();
  }, [active, xPercent, flip, tagged]);

  // Cursor movement changes the anchor, but only opening or closing changes the targets.
  useLayoutEffect(() => {
    const root = rootRef.current;
    const plot = plotRef.current;
    const tip = tipRef.current;
    if (!active || !root || !plot || !tip || typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(() => measure());
    observer.observe(root);
    observer.observe(plot);
    observer.observe(tip);
    return () => observer.disconnect();
  }, [active]);

  return { rootRef, plotRef, tipRef };
}
