import { useStableList } from "../../../../hooks/use-stable-list";
import { drawnPairs, layoutMap, type MapLayout } from "../talk-map-layout";
import { type MapRoute, routePairs } from "../talk-map-routes";
import { MAX_MAP_PAIRS, pairsAt, pairWeight, type TalkData } from "../talk-model";
import type { TalkNode, TalkPair } from "../talk-types";

/** With fewer messages than this on the busiest link, no link gets the full width. */
const FULL_WEIGHT = 4;

export interface UseTalkDrawingOptions extends Omit<TalkData, "now"> {
  nodes: readonly TalkNode[];
  /** Time of the last message that counts. It is not the clock, so the drawing waits for a message. */
  until: number;
  width: number;
  height: number;
}

export interface TalkDrawing {
  /** The heaviest pairs, up to the limit of the map. */
  pairs: readonly TalkPair[];
  layout: MapLayout;
  routes: ReadonlyMap<string, MapRoute>;
  /** Messages of all pairs. */
  total: number;
  /** Weight of a link with the full width. */
  most: number;
}

/** Places and links of the talk map. They change with the members or with a new message. */
export function useTalkDrawing({
  nodes,
  messages,
  pairs: givenPairs,
  until,
  width,
  height,
}: UseTalkDrawingOptions): TalkDrawing {
  const pairs = useStableList(givenPairs);
  const all = pairsAt({ messages, pairs, now: until });
  const drawn = drawnPairs(all, nodes, MAX_MAP_PAIRS);
  // Places come from all pairs, so a node keeps its place while the clock moves.
  const layout = layoutMap(
    nodes,
    drawnPairs(pairsAt({ messages, pairs, now: Infinity }), nodes, MAX_MAP_PAIRS),
    width,
    height
  );
  return {
    pairs: drawn,
    layout,
    routes: routePairs(drawn, layout),
    total: all.reduce((sum, pair) => sum + pairWeight(pair), 0),
    most: Math.max(FULL_WEIGHT, ...drawn.map(pairWeight)),
  };
}
