import { type KeyboardEvent, useEffect, useRef, useState } from "react";

import { hasKeyModifier } from "../../../../lib/key-modifier";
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

/**
 * Keyboard focus and selection. One node and one link are in the tab order. The handlers read the
 * drawing at the time of the event, so they stay the same and one change does not reach every node.
 */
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
  const latest = useRef({ layout, keys, selectedKey, onSelectPair });
  useEffect(() => {
    latest.current = { layout, keys, selectedKey, onSelectPair };
  }, [layout, keys, selectedKey, onSelectPair]);

  const register = (id: string) => (element: HTMLElement | null) => {
    if (element) elements.current.set(id, element);
    else elements.current.delete(id);
  };
  const selectPair = (pair: PairEnds) => {
    const key = keyOfPair(pair);
    const { selectedKey: held, onSelectPair: select } = latest.current;
    setActivePair(key);
    select?.(key === held ? null : { a: pair.a, b: pair.b });
  };
  const handleNodeKey = (event: KeyboardEvent<HTMLElement>, id: string) => {
    if (hasKeyModifier(event)) return;
    const direction = DIRECTION[event.key];
    if (!direction) return;
    event.preventDefault();
    const next = nodeToward(latest.current.layout, id, direction);
    if (!next) return;
    setActiveNode(next);
    elements.current.get(next)?.focus();
  };
  const handlePairKey = (event: KeyboardEvent<HTMLElement>, key: string) => {
    if (hasKeyModifier(event)) return;
    const direction = DIRECTION[event.key];
    const { keys: links, selectedKey: held, onSelectPair: select } = latest.current;
    if (event.key === "Escape" && held) {
      event.preventDefault();
      select?.(null);
    }
    if (!direction) return;
    event.preventDefault();
    const step = direction === "right" || direction === "down" ? 1 : -1;
    const next = links[(links.indexOf(key) + step + links.length) % links.length];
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
