import { useLayoutEffect, useRef, useState } from "react";

/**
 * Measures the actual rendered label pills inside the row's model line (Q16, Round 4–5).
 * Prioritizes up to two label names ahead of the optional agent name, reserves space for `+N`,
 * and falls back to the 16 px Tag icon only when the first name + required count cannot fit.
 */
export function useLabelFit(layout: "inline" | "board", total: number) {
  const container = useRef<HTMLSpanElement>(null);
  const samples = useRef<HTMLSpanElement>(null);
  const [limit, setLimit] = useState(layout === "board" ? Math.min(total, 3) : 0);
  const [compactAgent, setCompactAgent] = useState(false);

  useLayoutEffect(() => {
    const slot = container.current;
    if (!slot) return;
    const strip = samples.current;
    const name =
      strip && slot.parentElement?.querySelector<HTMLElement>('[data-slot="session-agent-name"]');

    const measure = () => {
      const width = slot.getBoundingClientRect().width;
      if (!strip) {
        if (width <= 0) {
          setLimit(Math.min(total, 2));
          return;
        }
        setLimit(Math.min(total, [95, 196, 315].filter(min => min <= width).length));
        return;
      }
      const gap = parseFloat(getComputedStyle(strip).columnGap) || 4;
      const [counter = 0, ...pills] = Array.from(
        strip.children,
        el => el.getBoundingClientRect().width
      );
      if (width <= 0 && pills.every(pill => pill === 0)) {
        setCompactAgent(false);
        setLimit(0);
        return;
      }
      let used = 0;
      const required = pills.map((pill, index) => {
        used += pill + (index ? gap : 0);
        const reserve = index + 1 < total ? gap + counter : 0;
        return used + reserve;
      });
      const nameWidth = name?.getBoundingClientRect().width ?? 0;
      const available = width + (slot.hasAttribute("data-compact-agent") ? 0 : nameWidth);
      const priority = required[1] ?? required[0] ?? 0;
      const compact = Boolean(name) && (!nameWidth || available - nameWidth < priority);
      const room = compact ? available : available - nameWidth;
      const fit = required.filter(w => w <= room).length;
      setCompactAgent(compact);
      setLimit(compact ? Math.min(fit, 2) : fit);
    };

    const observer = typeof ResizeObserver !== "undefined" ? new ResizeObserver(measure) : null;
    if (observer) {
      observer.observe(slot);
      if (name) observer.observe(name);
      if (strip) {
        for (const child of strip.children) observer.observe(child);
      }
    }
    measure();
    return () => observer?.disconnect();
  }, [layout, total]);

  return { container, samples, limit, compactAgent };
}
