import { useReducedMotionConfig } from "motion/react";
import { type KeyboardEvent, useRef, useState } from "react";

import { useMeasure } from "../../../../hooks/use-measure";
import {
  drawnPairs,
  layoutMap,
  type MapDirection,
  mapHeight,
  nodeToward,
} from "../talk-map-layout";
import { routePairs } from "../talk-map-routes";
import {
  freshMessages,
  keyOfPair,
  MAX_MAP_PAIRS,
  pairKey,
  pairsAt,
  pairWeight,
  type TalkData,
} from "../talk-model";
import type { TalkNode, TalkPair } from "../talk-types";

/** Width before the first measurement, so the first render has a real map. */
const FALLBACK_WIDTH = 640;
/** With fewer messages than this on the busiest link, no link gets the full width. */
const FULL_WEIGHT = 4;

const DIRECTION: Record<string, MapDirection> = {
  ArrowUp: "up",
  ArrowDown: "down",
  ArrowLeft: "left",
  ArrowRight: "right",
};

export type PairEnds = Pick<TalkPair, "a" | "b">;

export interface UseTalkMapOptions extends TalkData {
  nodes: readonly TalkNode[];
  height: number;
  freshMs: number;
  selectedPair: PairEnds | null;
  onSelectPair?: (pair: PairEnds | null) => void;
}

type Pointed = { kind: "node"; id: string } | { kind: "pair"; id: string };

/** Layout, focus and highlight of the talk map. */
export function useTalkMap({
  nodes,
  messages,
  pairs,
  now,
  height,
  freshMs,
  selectedPair,
  onSelectPair,
}: UseTalkMapOptions) {
  const reduced = useReducedMotionConfig() ?? false;
  const [stageRef, stage] = useMeasure<HTMLDivElement>();
  const [pointed, setPointed] = useState<Pointed | null>(null);
  const [activeNode, setActiveNode] = useState<string | null>(null);
  const [activePair, setActivePair] = useState<string | null>(null);
  const elements = useRef(new Map<string, HTMLElement>());

  const all = pairsAt({ messages, pairs, now });
  const drawn = drawnPairs(all, nodes, MAX_MAP_PAIRS);
  // Places come from all pairs, so a node keeps its place while the clock moves.
  const layout = layoutMap(
    nodes,
    drawnPairs(pairsAt({ messages, pairs, now: Infinity }), nodes, MAX_MAP_PAIRS),
    stage.width || FALLBACK_WIDTH,
    mapHeight(nodes.length, height)
  );
  const routes = routePairs(drawn, layout);
  const selectedKey = selectedPair ? keyOfPair(selectedPair) : null;
  const lit = pointed ?? (selectedKey ? { kind: "pair" as const, id: selectedKey } : null);
  const litPairs = lit
    ? new Set(
        drawn.flatMap(pair => {
          const key = keyOfPair(pair);
          const on = lit.kind === "pair" ? key === lit.id : pair.a === lit.id || pair.b === lit.id;
          return on ? [key] : [];
        })
      )
    : null;
  const litNodes = lit
    ? new Set([
        ...(lit.kind === "node" ? [lit.id] : []),
        ...drawn.flatMap(pair => (litPairs?.has(keyOfPair(pair)) ? [pair.a, pair.b] : [])),
      ])
    : null;

  const register = (id: string) => (element: HTMLElement | null) => {
    if (element) elements.current.set(id, element);
    else elements.current.delete(id);
  };
  const point = (next: Pointed) => setPointed(next);
  const unpoint = (id: string) => setPointed(prev => (prev?.id === id ? null : prev));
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
    const index = drawn.findIndex(pair => keyOfPair(pair) === key);
    const next = drawn[(index + step + drawn.length) % drawn.length];
    if (!next) return;
    setActivePair(keyOfPair(next));
    elements.current.get(keyOfPair(next))?.focus();
  };

  const firstPair = drawn[0] ? keyOfPair(drawn[0]) : null;
  return {
    reduced,
    stageRef,
    layout,
    routes,
    pairs: drawn,
    total: all.reduce((sum, pair) => sum + pairWeight(pair), 0),
    most: Math.max(FULL_WEIGHT, ...drawn.map(pairWeight)),
    centerId: (nodes.find(node => node.center) ?? nodes[0])?.id,
    fresh: freshMessages(messages, now, freshMs).flatMap(message =>
      [...new Set(message.to)].flatMap(to => {
        const route = to === message.from ? undefined : routes.get(pairKey(message.from, to));
        return route ? [{ message, to, route, key: pairKey(message.from, to) }] : [];
      })
    ),
    selectedKey,
    litPairs,
    litNodes,
    nodeStop: activeNode && layout.spots.has(activeNode) ? activeNode : nodes[0]?.id,
    pairStop: activePair && routes.has(activePair) ? activePair : (selectedKey ?? firstPair),
    register,
    point,
    unpoint,
    selectPair,
    handleNodeKey,
    handlePairKey,
  };
}

export type TalkMapState = ReturnType<typeof useTalkMap>;
export type FreshTalk = TalkMapState["fresh"][number];
