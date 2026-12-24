import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/ui_trace_charts";
import { m as motionElement } from "motion/react";

import { MOTION_EASE_OUT } from "../../../lib/motion";
import { cn } from "../../../lib/utils";
import type { TalkMapState } from "./hooks/use-talk-map";
import type { FreshTalk } from "./talk-map-highlight";
import { keyOfPair, pairWeight } from "./talk-model";
import { messageCountText } from "./talk-texts";
import type { TalkNode, TalkPair } from "./talk-types";

const TRAVEL_S = 1.1;

export interface TalkMapLinksProps {
  map: TalkMapState;
  nodes: ReadonlyMap<string, TalkNode>;
  locale: Locale;
}

/** The end that is not in the middle gives the color, so links of one group look the same. */
function linkColor(pair: TalkPair, map: TalkMapState, nodes: TalkMapLinksProps["nodes"]): string {
  const owner = pair.a === map.centerId ? pair.b : pair.a;
  return nodes.get(owner)?.color ?? "var(--color-subtle)";
}

function freshInk({ message, to }: FreshTalk, nodes: TalkMapLinksProps["nodes"]): string {
  if (message.kind === "problem") return "var(--color-destructive)";
  if (nodes.get(to)?.self || nodes.get(message.from)?.self) return "var(--color-attn)";
  return "var(--color-brand)";
}

/** The lines. Weight gives the width and the strength of the color. */
export function TalkMapLines({ map, nodes }: Omit<TalkMapLinksProps, "locale">) {
  const problems = new Set(
    map.fresh.flatMap(item => (item.message.kind === "problem" ? [item.key] : []))
  );
  return (
    <svg
      aria-hidden="true"
      className="absolute inset-0 overflow-visible"
      height={map.layout.height}
      width={map.layout.width}
    >
      {map.pairs.map(pair => {
        const key = keyOfPair(pair);
        const route = map.routes.get(key);
        if (!route) return null;
        const share = pairWeight(pair) / map.most;
        const lit = map.litPairs?.has(key) ?? false;
        const strength = lit ? 1 : 0.35 + share * 0.65;
        return (
          <g
            className={cn(
              "transition-opacity duration-slow ease-out",
              map.litPairs && !lit && "opacity-15"
            )}
            key={key}
          >
            <motionElement.path
              animate={{ pathLength: 1, opacity: strength }}
              className="transition-[d,stroke,stroke-width] duration-slow ease-out"
              d={route.d}
              fill="none"
              initial={map.reduced ? false : { pathLength: 0, opacity: 0 }}
              stroke={problems.has(key) ? "var(--color-destructive)" : linkColor(pair, map, nodes)}
              strokeLinecap="round"
              strokeWidth={1 + share * 3 + (key === map.selectedKey ? 1 : 0)}
              transition={{ duration: map.reduced ? 0 : 0.5, ease: MOTION_EASE_OUT }}
            />
            <path
              className="pointer-events-auto cursor-pointer"
              d={route.d}
              fill="none"
              onClick={() => map.selectPair(pair)}
              onPointerEnter={() => map.point({ kind: "pair", id: key })}
              onPointerLeave={() => map.unpoint(key)}
              stroke="transparent"
              strokeWidth={12}
            />
          </g>
        );
      })}
    </svg>
  );
}

/** One button for each link. It shows the count while the link has the highlight. */
export function TalkMapCounts({ map, nodes, locale }: TalkMapLinksProps) {
  return (
    <>
      {map.pairs.map(pair => {
        const key = keyOfPair(pair);
        const route = map.routes.get(key);
        if (!route) return null;
        const lit = map.litPairs?.has(key) ?? false;
        return (
          <button
            aria-label={m.ui_trace_charts_pair_label(
              {
                first: nodes.get(pair.a)?.name ?? pair.a,
                second: nodes.get(pair.b)?.name ?? pair.b,
                messages: messageCountText(pairWeight(pair), locale),
              },
              { locale }
            )}
            aria-pressed={key === map.selectedKey}
            className={cn(
              "absolute z-10 grid h-5 min-w-5 -translate-1/2 place-items-center rounded-pill bg-card px-1.5 text-micro font-medium text-fg-strong tabular-nums shadow-card outline-none",
              "transition-opacity duration-fast ease-out focus-visible:pointer-events-auto focus-visible:opacity-100 focus-visible:shadow-focus-ring",
              lit ? "pointer-events-auto opacity-100" : "pointer-events-none opacity-0"
            )}
            data-talk-pair={key}
            key={key}
            onBlur={() => map.unpoint(key)}
            onClick={() => map.selectPair(pair)}
            onFocus={() => map.point({ kind: "pair", id: key })}
            onKeyDown={event => map.handlePairKey(event, key)}
            ref={map.register(key)}
            style={{ left: route.middle.x, top: route.middle.y }}
            tabIndex={key === map.pairStop ? 0 : -1}
            type="button"
          >
            {pairWeight(pair)}
          </button>
        );
      })}
    </>
  );
}

/** A new message travels one time from its author to its reader. */
export function TalkMapTravel({ map, nodes }: Omit<TalkMapLinksProps, "locale">) {
  const travelling = map.reduced ? [] : map.fresh;
  return (
    <>
      {travelling.map(item => {
        const forward = item.route.startId === item.message.from;
        return (
          <motionElement.span
            animate={{
              offsetDistance: forward ? ["0%", "100%"] : ["100%", "0%"],
              opacity: [0, 1, 1, 0],
            }}
            aria-hidden="true"
            className="absolute top-0 left-0 size-2 rounded-pill"
            initial={{ offsetDistance: forward ? "0%" : "100%", opacity: 0 }}
            key={`${item.message.seq}-${item.to}`}
            style={{ offsetPath: `path("${item.route.d}")`, background: freshInk(item, nodes) }}
            transition={{ duration: TRAVEL_S, ease: "easeInOut" }}
          />
        );
      })}
    </>
  );
}
