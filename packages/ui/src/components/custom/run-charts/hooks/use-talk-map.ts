import { useReducedMotionConfig } from "motion/react";
import { useState } from "react";

import { useMeasure } from "../../../../hooks/use-measure";
import { freshOnRoutes, highlightOf, type MapTarget } from "../talk-map-highlight";
import { drawnPairs, layoutMap, mapHeight } from "../talk-map-layout";
import { routePairs } from "../talk-map-routes";
import { keyOfPair, MAX_MAP_PAIRS, pairsAt, pairWeight, type TalkData } from "../talk-model";
import type { TalkNode } from "../talk-types";
import { type PairEnds, useTalkMapFocus } from "./use-talk-map-focus";

/** Width before the first measurement, so the first render has a real map. */
const FALLBACK_WIDTH = 640;
/** With fewer messages than this on the busiest link, no link gets the full width. */
const FULL_WEIGHT = 4;

export interface UseTalkMapOptions extends TalkData {
  nodes: readonly TalkNode[];
  height: number;
  freshMs: number;
  selectedPair: PairEnds | null;
  onSelectPair?: (pair: PairEnds | null) => void;
}

/** Layout and highlight of the talk map. The ref stands alone, because the render reads the map. */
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
  const [pointed, setPointed] = useState<MapTarget | null>(null);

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
  const selected: MapTarget | null = selectedKey ? { kind: "pair", id: selectedKey } : null;
  const highlight = highlightOf(drawn, pointed ?? selected);
  const focus = useTalkMapFocus({ nodes, drawn, layout, selectedKey, onSelectPair });

  const map = {
    ...focus,
    reduced,
    layout,
    routes,
    pairs: drawn,
    total: all.reduce((sum, pair) => sum + pairWeight(pair), 0),
    most: Math.max(FULL_WEIGHT, ...drawn.map(pairWeight)),
    centerId: (nodes.find(node => node.center) ?? nodes[0])?.id,
    fresh: freshOnRoutes(messages, routes, now, freshMs),
    selectedKey,
    litPairs: highlight?.pairs ?? null,
    litNodes: highlight?.nodes ?? null,
    point: (next: MapTarget) => setPointed(next),
    unpoint: (id: string) => setPointed(prev => (prev?.id === id ? null : prev)),
  };
  return { stageRef, map };
}

export type TalkMapState = ReturnType<typeof useTalkMap>["map"];
