import { m as motionElement } from "motion/react";
import { memo } from "react";

import { Check, Clock, type LucideIcon, TriangleAlert } from "../../../icons";
import { cn } from "../../../lib/utils";
import { HoverCard, HoverCardContent, HoverCardTrigger } from "../../hover-card";
import type { TalkMapState } from "./hooks/use-talk-map";
import { TalkMapCard } from "./talk-map-card";
import type { MapSpot } from "./talk-map-layout";
import type { RenderTalkMark, TalkNode, TalkNodeState } from "./talk-types";

/** Share of the node that its face fills. */
const FACE_SHARE = 0.68;

const BADGE: Partial<Record<TalkNodeState, { icon: LucideIcon; className: string }>> = {
  attention: { icon: Clock, className: "bg-attn text-canvas" },
  failed: { icon: TriangleAlert, className: "bg-destructive text-canvas" },
  done: { icon: Check, className: "bg-success-tint text-success" },
};

/** A colored line that moves around a node that needs a person or has a problem. */
function NodeOutline({ size, color, still }: { size: number; color: string; still: boolean }) {
  const side = size + 4;
  const radius = side * 0.24;
  const length = 4 * (side - 2 * radius) + 2 * Math.PI * radius;
  const box = {
    x: 1,
    y: 1,
    width: side - 2,
    height: side - 2,
    rx: radius,
    fill: "none",
    stroke: color,
    strokeWidth: 1.5,
  };
  return (
    <svg aria-hidden="true" className="absolute -inset-0.5" height={side} width={side}>
      <rect {...box} strokeOpacity={still ? 0.8 : 0.25} />
      {still ? null : (
        <motionElement.rect
          {...box}
          animate={{ strokeDashoffset: [0, -length] }}
          strokeDasharray={`${length * 0.35} ${length * 0.65}`}
          strokeLinecap="round"
          transition={{ duration: 2.6, ease: "linear", repeat: Number.POSITIVE_INFINITY }}
        />
      )}
    </svg>
  );
}

function NodeLabel({
  name,
  state,
  stateText,
  ring,
  labelAbove,
}: Pick<TalkNode, "name" | "state" | "stateText"> & Pick<MapSpot, "ring" | "labelAbove">) {
  const urgent = state === "attention" || state === "failed";
  return (
    <span
      aria-hidden="true"
      className={cn(
        "pointer-events-none absolute left-1/2 flex w-max -translate-x-1/2 flex-col items-center rounded-xs bg-card px-1 text-meta leading-4 shadow-[0_0_6px_2px_var(--color-card)]",
        labelAbove ? "bottom-full mb-1.5" : "top-full mt-1.5"
      )}
    >
      <span
        className={cn(
          "max-w-32 truncate @max-[520px]/map:max-w-16",
          ring === 2 ? "text-fg-2" : "font-medium text-fg-strong"
        )}
        dir="auto"
      >
        {name}
      </span>
      {urgent ? (
        <span
          className={cn(
            "max-w-32 truncate text-micro @max-[520px]/map:hidden",
            state === "failed" ? "text-destructive" : "text-attn"
          )}
        >
          {stateText}
        </span>
      ) : null}
    </span>
  );
}

interface TalkMapNodeProps
  extends
    TalkNode,
    MapSpot,
    Pick<TalkMapState, "point" | "unpoint" | "register" | "handleNodeKey" | "reduced"> {
  /** Another node or link has the highlight. */
  dim: boolean;
  /** The node is in the tab order. */
  stop: boolean;
  renderMark: RenderTalkMark;
  onOpenNode?: (id: string) => void;
}

/**
 * A participant on the map: its face, its name and its state. The compiler keeps a list as one value,
 * so `memo` checks each node. Every prop is a plain value or a handler that stays the same.
 */
const TalkMapNode = memo(function TalkMapNode({
  id,
  name,
  state,
  stateText,
  detail,
  doing,
  x,
  y,
  ring,
  size,
  labelAbove,
  dim,
  stop,
  reduced,
  renderMark,
  onOpenNode,
  point,
  unpoint,
  register,
  handleNodeKey,
}: TalkMapNodeProps) {
  const badge = BADGE[state];
  const Badge = badge?.icon;
  const urgent = state === "attention" || state === "failed";
  return (
    <div
      className={cn(
        "absolute top-0 left-0 transition-[transform,opacity] duration-slow ease-out",
        dim && "opacity-30",
        ring === 0 ? "z-2" : "z-1"
      )}
      style={{
        width: size,
        height: size,
        transform: `translate(${x - size / 2}px, ${y - size / 2}px)`,
      }}
    >
      <div className="relative size-full animate-in duration-slow fade-in-0 zoom-in-90">
        {state === "working" ? (
          <span
            aria-hidden="true"
            className={cn(
              "absolute -inset-1.5 rounded-pill bg-brand/15",
              !reduced && "animate-pulse"
            )}
          />
        ) : null}
        <HoverCard>
          <HoverCardTrigger
            aria-label={[name, stateText, doing].filter(Boolean).join(", ")}
            className="pointer-events-auto relative grid size-full place-items-center rounded-lg text-fg-2 outline-none focus-visible:shadow-focus-ring"
            data-talk-node={id}
            onBlur={() => unpoint(id)}
            onClick={() => onOpenNode?.(id)}
            onFocus={() => point({ kind: "node", id })}
            onKeyDown={event => handleNodeKey(event, id)}
            onPointerEnter={() => point({ kind: "node", id })}
            onPointerLeave={() => unpoint(id)}
            ref={register(id)}
            render={<button type="button" />}
            tabIndex={stop ? 0 : -1}
          >
            {renderMark(id, Math.round(size * FACE_SHARE))}
          </HoverCardTrigger>
          <HoverCardContent align="center" className="w-72">
            <TalkMapCard
              detail={detail}
              doing={doing}
              id={id}
              name={name}
              renderMark={renderMark}
              state={state}
              stateText={stateText}
            />
          </HoverCardContent>
        </HoverCard>
        {urgent ? (
          <NodeOutline
            color={state === "failed" ? "var(--color-destructive)" : "var(--color-attn)"}
            size={size}
            still={reduced}
          />
        ) : null}
        {badge && Badge ? (
          <span
            aria-hidden="true"
            className={cn(
              "pointer-events-none absolute -top-1.5 -right-1.5 grid size-3.5 place-items-center rounded-pill ring-2 ring-card",
              badge.className
            )}
          >
            <Badge className="size-2.5" />
          </span>
        ) : null}
        <NodeLabel
          labelAbove={labelAbove}
          name={name}
          ring={ring}
          state={state}
          stateText={stateText}
        />
      </div>
    </div>
  );
});

export interface TalkMapNodesProps extends Pick<TalkMapNodeProps, "renderMark" | "onOpenNode"> {
  map: TalkMapState;
}

/** All participants. A step of the clock does not change `map`, so it draws none of them again. */
export function TalkMapNodes({ map, renderMark, onOpenNode }: TalkMapNodesProps) {
  return (
    <>
      {map.nodes.map(node => {
        const spot = map.layout.spots.get(node.id);
        return spot ? (
          <TalkMapNode
            {...node}
            {...spot}
            dim={map.litNodes !== null && !map.litNodes.has(node.id)}
            handleNodeKey={map.handleNodeKey}
            key={node.id}
            onOpenNode={onOpenNode}
            point={map.point}
            reduced={map.reduced}
            register={map.register}
            renderMark={renderMark}
            stop={node.id === map.nodeStop}
            unpoint={map.unpoint}
          />
        ) : null;
      })}
    </>
  );
}
