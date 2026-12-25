import { useState, type FocusEvent, type KeyboardEvent, type MouseEvent } from "react";

import { hasKeyModifier } from "../../../../lib/key-modifier";
import { nextFlowNode, type FlowLayout } from "../token-flow-layout";
import type { FlowGraph } from "../token-flow-model";

function nodeKeyOf(target: EventTarget): string | null {
  if (!(target instanceof Element)) return null;
  return target.closest("[data-node]")?.getAttribute("data-node") ?? null;
}

/** Pointer, focus and keys of the token flow. A click or Enter pins the details of a card. */
export function useTokenFlow(graph: FlowGraph, layout: FlowLayout | null) {
  const [hovered, setHovered] = useState<string | null>(null);
  const [keyed, setKeyed] = useState<string | null>(null);
  const [focused, setFocused] = useState<string | null>(null);
  const [pinned, setPinned] = useState<string | null>(null);
  const known = (key: string | null) =>
    key !== null && graph.nodes.some(node => node.key === key) ? key : null;
  const pinnedKey = known(pinned);

  return {
    activeKey: known(hovered) ?? known(keyed) ?? pinnedKey,
    pinnedKey,
    tabStopKey: known(focused) ?? graph.nodes[0]?.key ?? null,
    plotProps: {
      onClick: (event: MouseEvent<HTMLElement>) => {
        const key = nodeKeyOf(event.target);
        if (key) setPinned(key === pinnedKey ? null : key);
      },
      onMouseOver: (event: MouseEvent<HTMLElement>) => setHovered(nodeKeyOf(event.target)),
      onMouseLeave: () => setHovered(null),
      onFocus: (event: FocusEvent<HTMLElement>) => {
        const key = nodeKeyOf(event.target);
        if (!key) return;
        setFocused(key);
        setKeyed(event.target.matches(":focus-visible") ? key : null);
      },
      onBlur: (event: FocusEvent<HTMLElement>) => {
        setKeyed(null);
        if (!event.currentTarget.contains(event.relatedTarget)) setPinned(null);
      },
      onKeyDown: (event: KeyboardEvent<HTMLElement>) => {
        if (hasKeyModifier(event)) return;
        if (event.key === "Escape" && pinnedKey !== null) {
          event.stopPropagation();
          setPinned(null);
          return;
        }
        const key = nodeKeyOf(event.target);
        if (!key || !layout || !/^(Arrow|Home$|End$)/.test(event.key)) return;
        event.preventDefault();
        const next = nextFlowNode(graph, layout, key, event.key);
        if (!next) return;
        const cards = event.currentTarget.querySelectorAll<HTMLElement>("[data-node]");
        Array.from(cards)
          .find(card => card.dataset.node === next.key)
          ?.focus();
      },
    },
  };
}
