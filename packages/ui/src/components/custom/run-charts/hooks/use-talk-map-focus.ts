import { type KeyboardEvent, useRef, useState } from "react";

import { type MapDirection, type MapLayout, nodeToward } from "../talk-map-layout";
import { keyOfPair } from "../talk-model";
import type { TalkNode, TalkPair } from "../talk-types";

const DIRECTION: Record<string, MapDirection> = {
  ArrowUp: "up",
  ArrowDown: "down",
  ArrowLeft: "left",
  ArrowRight: "right",
};

export type PairEnds = Pick<TalkPair, "a" | "b">;

export interface UseTalkMapFocusOptions {
  nodes: readonly TalkNode[];
  drawn: readonly TalkPair[];
  layout: MapLayout;
  selectedKey: string | null;
  onSelectPair?: (pair: PairEnds | null) => void;
}

/** Keyboard focus and selection. One node and one link are in the tab order. */
export function useTalkMapFocus({
  nodes,
  drawn,
  layout,
  selectedKey,
  onSelectPair,
}: UseTalkMapFocusOptions) {
  const [activeNode, setActiveNode] = useState<string | null>(null);
  const [activePair, setActivePair] = useState<string | null>(null);
  const elements = useRef(new Map<string, HTMLElement>());
  const keys = drawn.map(keyOfPair);

  const register = (id: string) => (element: HTMLElement | null) => {
    if (element) elements.current.set(id, element);
    else elements.current.delete(id);
  };
  const selectPair = (pair: PairEnds) => {
    const key = keyOfPair(pair);
    setActivePair(key);
    onSelectPair?.(key === selectedKey ? null : { a: pair.a, b: pair.b });
  };
  const handleNodeKey = (event: KeyboardEvent<HTMLElement>, id: string) => {
    const direction = DIRECTION[event.key];
    if (!direction) return;
    event.preventDefault();
    const next = nodeToward(layout, id, direction);
    if (!next) return;
    setActiveNode(next);
    elements.current.get(next)?.focus();
  };
  const handlePairKey = (event: KeyboardEvent<HTMLElement>, key: string) => {
    const direction = DIRECTION[event.key];
    if (event.key === "Escape" && selectedKey) {
      event.preventDefault();
      onSelectPair?.(null);
    }
    if (!direction) return;
    event.preventDefault();
    const step = direction === "right" || direction === "down" ? 1 : -1;
    const next = keys[(keys.indexOf(key) + step + keys.length) % keys.length];
    if (!next) return;
    setActivePair(next);
    elements.current.get(next)?.focus();
  };

  return {
    nodeStop: activeNode && layout.spots.has(activeNode) ? activeNode : nodes[0]?.id,
    pairStop:
      activePair && keys.includes(activePair) ? activePair : (selectedKey ?? keys[0] ?? null),
    register,
    selectPair,
    handleNodeKey,
    handlePairKey,
  };
}
