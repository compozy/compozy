/** Which links and nodes stand out, and which links have a new message. */
import type { MapRoute } from "./talk-map-routes";
import { freshMessages, keyOfPair, pairKey } from "./talk-model";
import type { TalkMessage, TalkPair } from "./talk-types";

/** The node or the link that the reader points at or selected. */
export type MapTarget = { kind: "node"; id: string } | { kind: "pair"; id: string };

export interface MapHighlight {
  pairs: ReadonlySet<string>;
  nodes: ReadonlySet<string>;
}

/** The links of the target and the nodes at their ends. Without a target, nothing stands out. */
export function highlightOf(
  drawn: readonly TalkPair[],
  target: MapTarget | null
): MapHighlight | null {
  if (!target) return null;
  const pairs = new Set<string>();
  const nodes = new Set<string>(target.kind === "node" ? [target.id] : []);
  for (const pair of drawn) {
    const key = keyOfPair(pair);
    const on =
      target.kind === "pair" ? key === target.id : pair.a === target.id || pair.b === target.id;
    if (!on) continue;
    pairs.add(key);
    nodes.add(pair.a).add(pair.b);
  }
  return { pairs, nodes };
}

export interface FreshTalk {
  message: TalkMessage;
  to: string;
  route: MapRoute;
  key: string;
}

/** The new messages, one time for each reader with a drawn link. */
export function freshOnRoutes(
  messages: readonly TalkMessage[],
  routes: ReadonlyMap<string, MapRoute>,
  now: number,
  freshMs: number
): readonly FreshTalk[] {
  return freshMessages(messages, now, freshMs).flatMap(message =>
    [...new Set(message.to)].flatMap(to => {
      const key = pairKey(message.from, to);
      const route = to === message.from ? undefined : routes.get(key);
      return route ? [{ message, to, route, key }] : [];
    })
  );
}

/** The links with a new problem. */
export function freshProblems(
  messages: readonly TalkMessage[],
  routes: ReadonlyMap<string, MapRoute>,
  now: number,
  freshMs: number
): readonly string[] {
  return freshOnRoutes(messages, routes, now, freshMs).flatMap(({ message, key }) =>
    message.kind === "problem" ? [key] : []
  );
}
