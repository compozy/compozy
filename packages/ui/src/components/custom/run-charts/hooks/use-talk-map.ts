import { useReducedMotionConfig } from "motion/react";
import { useState } from "react";

import { useMeasure } from "../../../../hooks/use-measure";
import { useStableList } from "../../../../hooks/use-stable-list";
import { freshProblems, highlightOf, type MapTarget } from "../talk-map-highlight";
import { mapHeight } from "../talk-map-layout";
import { keyOfPair, lastTalkAt, type TalkData } from "../talk-model";
import type { TalkNode } from "../talk-types";
import { useTalkDrawing } from "./use-talk-drawing";
import { type PairEnds, useTalkMapFocus } from "./use-talk-map-focus";

/** Width before the first measurement, so the first render has a real map. */
const FALLBACK_WIDTH = 640;

export interface UseTalkMapOptions extends TalkData {
  nodes: readonly TalkNode[];
  height: number;
  freshMs: number;
  selectedPair: PairEnds | null;
  onSelectPair?: (pair: PairEnds | null) => void;
}

/**
 * Layout and highlight of the talk map. `map` does not have the clock: it keeps its identity while a
 * replay moves between two messages. The ref stands alone, because the render reads the map.
 */
export function useTalkMap({
  nodes: givenNodes,
  messages,
  pairs: givenPairs,
  now,
  height,
  freshMs,
  selectedPair,
  onSelectPair,
}: UseTalkMapOptions) {
  const reduced = useReducedMotionConfig() ?? false;
  const [stageRef, stage] = useMeasure<HTMLDivElement>();
  const [pointed, setPointed] = useState<MapTarget | null>(null);

  const nodes = useStableList(givenNodes);
  const drawing = useTalkDrawing({
    nodes,
    messages,
    pairs: givenPairs,
    until: lastTalkAt(messages, now),
    width: stage.width || FALLBACK_WIDTH,
    height: mapHeight(nodes.length, height),
  });
  const { pairs, layout, routes } = drawing;
  const problems = useStableList(freshProblems(messages, routes, now, freshMs));
  const selectedKey = selectedPair ? keyOfPair(selectedPair) : null;
  const selected: MapTarget | null = selectedKey ? { kind: "pair", id: selectedKey } : null;
  const highlight = highlightOf(pairs, pointed ?? selected);
  const focus = useTalkMapFocus({ nodes, drawn: pairs, layout, selectedKey, onSelectPair });

  const map = {
    ...drawing,
    ...focus,
    nodes,
    byId: new Map(nodes.map(node => [node.id, node])),
    reduced,
    centerId: (nodes.find(node => node.center) ?? nodes[0])?.id,
    /** Links with a new problem. */
    problems,
    selectedKey,
    litPairs: highlight?.pairs ?? null,
    litNodes: highlight?.nodes ?? null,
    point: (next: MapTarget) => setPointed(next),
    unpoint: (id: string) => setPointed(prev => (prev?.id === id ? null : prev)),
  };
  return { stageRef, map };
}

export type TalkMapState = ReturnType<typeof useTalkMap>["map"];
