import * as m from "@compozy/i18n/messages/ui_trace_charts";
import { useLocale } from "@compozy/i18n/react";
import { m as motionElement } from "motion/react";
import { memo } from "react";

import { MOTION_EASE_OUT } from "../../../lib/motion";
import { cn } from "../../../lib/utils";
import type { TalkMapState } from "./hooks/use-talk-map";
import { type FreshTalk, freshOnRoutes } from "./talk-map-highlight";
import { keyOfPair, pairWeight } from "./talk-model";
import { messageCountText } from "./talk-texts";
import type { TalkMessage, TalkPair } from "./talk-types";

const TRAVEL_S = 1.1;

/** The end that is not in the middle gives the color, so links of one group look the same. */
function linkColor(pair: TalkPair, { byId, centerId }: TalkMapState): string {
  const owner = pair.a === centerId ? pair.b : pair.a;
  return byId.get(owner)?.color ?? "var(--color-subtle)";
}

function freshInk({ message, to }: FreshTalk, nodes: TalkMapState["byId"]): string {
  if (message.kind === "problem") return "var(--color-destructive)";
  if (nodes.get(to)?.self || nodes.get(message.from)?.self) return "var(--color-attn)";
  return "var(--color-brand)";
}

interface LinkProps extends Pick<TalkMapState, "point" | "unpoint" | "selectPair"> {
  /** Key of the pair. */
  id: string;
  a: string;
  b: string;
  lit: boolean;
  selected: boolean;
}

interface TalkMapLineProps extends LinkProps {
  d: string;
  /** Weight of the link against the heaviest one, from 0 to 1. */
  share: number;
  stroke: string;
  dim: boolean;
  reduced: boolean;
}

/** `memo` checks each line, because the compiler keeps a list as one value. */
const TalkMapLine = memo(function TalkMapLine({
  id,
  a,
  b,
  d,
  share,
  stroke,
  lit,
  dim,
  selected,
  reduced,
  point,
  unpoint,
  selectPair,
}: TalkMapLineProps) {
  return (
    <g className={cn("transition-opacity duration-slow ease-out", dim && "opacity-15")}>
      <motionElement.path
        animate={{ pathLength: 1, opacity: lit ? 1 : 0.35 + share * 0.65 }}
        className="transition-[d,stroke,stroke-width] duration-slow ease-out"
        d={d}
        fill="none"
        initial={reduced ? false : { pathLength: 0, opacity: 0 }}
        stroke={stroke}
        strokeLinecap="round"
        strokeWidth={1 + share * 3 + (selected ? 1 : 0)}
        transition={{ duration: reduced ? 0 : 0.5, ease: MOTION_EASE_OUT }}
      />
      <path
        className="pointer-events-auto cursor-pointer"
        d={d}
        fill="none"
        onClick={() => selectPair({ a, b })}
        onPointerEnter={() => point({ kind: "pair", id })}
        onPointerLeave={() => unpoint(id)}
        stroke="transparent"
        strokeWidth={12}
      />
    </g>
  );
});

/** The lines. Weight gives the width and the strength of the color. */
export function TalkMapLines({ map }: { map: TalkMapState }) {
  const problems = new Set(map.problems);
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
        const lit = map.litPairs?.has(key) ?? false;
        return (
          <TalkMapLine
            a={pair.a}
            b={pair.b}
            d={route.d}
            dim={map.litPairs !== null && !lit}
            id={key}
            key={key}
            lit={lit}
            point={map.point}
            reduced={map.reduced}
            selected={key === map.selectedKey}
            selectPair={map.selectPair}
            share={pairWeight(pair) / map.most}
            stroke={problems.has(key) ? "var(--color-destructive)" : linkColor(pair, map)}
            unpoint={map.unpoint}
          />
        );
      })}
    </svg>
  );
}

interface TalkMapCountProps extends LinkProps, Pick<TalkMapState, "register" | "handlePairKey"> {
  first: string;
  second: string;
  weight: number;
  x: number;
  y: number;
  /** The link is in the tab order. */
  stop: boolean;
}

/** `memo` for the same reason as `TalkMapLine`. */
const TalkMapCount = memo(function TalkMapCount({
  id,
  a,
  b,
  first,
  second,
  weight,
  x,
  y,
  lit,
  selected,
  stop,
  point,
  unpoint,
  selectPair,
  register,
  handlePairKey,
}: TalkMapCountProps) {
  const locale = useLocale();
  return (
    <button
      aria-label={m.ui_trace_charts_pair_label(
        { first, second, messages: messageCountText(weight, locale) },
        { locale }
      )}
      aria-pressed={selected}
      className={cn(
        "absolute z-10 grid h-5 min-w-5 -translate-1/2 place-items-center rounded-pill bg-card px-1.5 text-micro font-medium text-fg-strong tabular-nums shadow-card outline-none",
        "transition-opacity duration-fast ease-out focus-visible:pointer-events-auto focus-visible:opacity-100 focus-visible:shadow-focus-ring",
        lit ? "pointer-events-auto opacity-100" : "pointer-events-none opacity-0"
      )}
      data-talk-pair={id}
      onBlur={() => unpoint(id)}
      onClick={() => selectPair({ a, b })}
      onFocus={() => point({ kind: "pair", id })}
      onKeyDown={event => handlePairKey(event, id)}
      ref={register(id)}
      style={{ left: x, top: y }}
      tabIndex={stop ? 0 : -1}
      type="button"
    >
      {weight}
    </button>
  );
});

/** One button for each link. It shows the count while the link has the highlight. */
export function TalkMapCounts({ map }: { map: TalkMapState }) {
  return (
    <>
      {map.pairs.map(pair => {
        const key = keyOfPair(pair);
        const route = map.routes.get(key);
        if (!route) return null;
        return (
          <TalkMapCount
            a={pair.a}
            b={pair.b}
            first={map.byId.get(pair.a)?.name ?? pair.a}
            handlePairKey={map.handlePairKey}
            id={key}
            key={key}
            lit={map.litPairs?.has(key) ?? false}
            point={map.point}
            register={map.register}
            second={map.byId.get(pair.b)?.name ?? pair.b}
            selected={key === map.selectedKey}
            selectPair={map.selectPair}
            stop={key === map.pairStop}
            unpoint={map.unpoint}
            weight={pairWeight(pair)}
            x={route.middle.x}
            y={route.middle.y}
          />
        );
      })}
    </>
  );
}

export interface TalkMapTravelProps {
  map: TalkMapState;
  messages: readonly TalkMessage[];
  now: number;
  freshMs: number;
}

/** A new message travels one time from its author to its reader. This part follows the clock. */
export function TalkMapTravel({ map, messages, now, freshMs }: TalkMapTravelProps) {
  const travelling = map.reduced ? [] : freshOnRoutes(messages, map.routes, now, freshMs);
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
            style={{
              offsetPath: `path("${item.route.d}")`,
              background: freshInk(item, map.byId),
            }}
            transition={{ duration: TRAVEL_S, ease: "easeInOut" }}
          />
        );
      })}
    </>
  );
}
