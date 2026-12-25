import { type KeyboardEvent, useRef, useState } from "react";

import { useMeasure } from "../../../../hooks/use-measure";
import { hasKeyModifier } from "../../../../lib/key-modifier";
import { lengthTicks } from "../shared/time-scale";
import { flameDomain, flameLayout } from "../trace-flame-model";
import type { TraceTurn } from "../trace-types";

/** Width before the first measurement. */
const FALLBACK_WIDTH = 600;

export interface UseTraceFlameOptions {
  turn: TraceTurn;
  color: string;
  now: number;
}

/** Zoom, keyboard focus and size of the flame. */
export function useTraceFlame({ turn, color, now }: UseTraceFlameOptions) {
  const [zoomedId, setZoomedId] = useState<string | null>(null);
  const [activeId, setActiveId] = useState<string | null>(null);
  const [measureRef, { width }] = useMeasure<HTMLDivElement>();
  const elements = useRef(new Map<string, HTMLElement>());

  const { blocks, lanes } = flameLayout(turn, color, now);
  const zoomed = blocks.find(block => block.node.id === zoomedId)?.node ?? null;
  const domain = flameDomain(turn, zoomed, now);
  const root = blocks[0]!;
  const calls = blocks.slice(1);
  const tabStop = blocks.some(block => block.node.id === activeId) ? activeId : root.node.id;

  const focusBlock = (id: string | undefined) => {
    if (!id) return;
    setActiveId(id);
    elements.current.get(id)?.focus();
  };
  const toggleZoom = (id: string) => {
    setActiveId(id);
    setZoomedId(prev => (prev === id || id === root.node.id ? null : id));
  };
  const handleKeyDown = (event: KeyboardEvent<HTMLElement>, id: string) => {
    if (hasKeyModifier(event)) return;
    const index = calls.findIndex(block => block.node.id === id);
    const moves: Record<string, () => void> = {
      ArrowRight: () => index >= 0 && focusBlock(calls[index + 1]?.node.id),
      ArrowLeft: () => focusBlock(calls[index - 1]?.node.id),
      ArrowDown: () => index < 0 && focusBlock(calls[0]?.node.id),
      ArrowUp: () => focusBlock(root.node.id),
      Home: () => focusBlock(root.node.id),
      End: () => focusBlock(calls.at(-1)?.node.id),
      Escape: () => setZoomedId(null),
    };
    const move = moves[event.key];
    if (!move || (event.key === "Escape" && zoomedId === null)) return;
    event.preventDefault();
    if (event.key === "Escape") event.stopPropagation();
    move();
  };
  const registerBlock = (id: string) => (element: HTMLElement | null) => {
    if (element) elements.current.set(id, element);
    else elements.current.delete(id);
  };

  return {
    blocks,
    lanes,
    domain,
    ticks: lengthTicks({ from: 0, to: domain.range, width: width || FALLBACK_WIDTH }),
    width,
    measureRef,
    zoomed,
    tabStop,
    resetZoom: () => setZoomedId(null),
    toggleZoom,
    registerBlock,
    handleKeyDown,
  };
}
