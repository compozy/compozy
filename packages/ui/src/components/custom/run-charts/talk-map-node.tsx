import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/ui_trace_charts";
import { m as motionElement } from "motion/react";

import {
  ArrowLeft,
  ArrowRight,
  Check,
  Clock,
  type LucideIcon,
  TriangleAlert,
} from "../../../icons";
import { cn } from "../../../lib/utils";
import { HoverCard, HoverCardContent, HoverCardTrigger } from "../../hover-card";
import { Pill } from "../pill";
import type { PillTone } from "../pill-types";
import type { TalkMapState } from "./hooks/use-talk-map";
import { TalkKindIcon } from "./talk-kinds";
import type { MapSpot } from "./talk-map-layout";
import { inOrder, pairWeight } from "./talk-model";
import { messageCountText, namesText } from "./talk-texts";
import type { RenderTalkMark, TalkMessage, TalkNode, TalkNodeState } from "./talk-types";

const RECENT = 4;
/** Share of the node that its face fills. */
const FACE_SHARE = 0.68;

const STATE_TONE: Record<TalkNodeState, PillTone> = {
  working: "brand",
  attention: "attn",
  waiting: "neutral",
  idle: "neutral",
  failed: "destructive",
  done: "success",
};

const BADGE: Partial<Record<TalkNodeState, { icon: LucideIcon; className: string }>> = {
  attention: { icon: Clock, className: "bg-attn text-canvas" },
  failed: { icon: TriangleAlert, className: "bg-destructive text-canvas" },
  done: { icon: Check, className: "bg-success-tint text-success" },
};

export interface TalkMapNodeProps {
  node: TalkNode;
  spot: MapSpot;
  map: TalkMapState;
  nodes: ReadonlyMap<string, TalkNode>;
  messages: readonly TalkMessage[];
  now: number;
  locale: Locale;
  renderMark: RenderTalkMark;
  onOpenNode?: (id: string) => void;
}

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

function NodeCard({
  node,
  map,
  nodes,
  messages,
  now,
  locale,
  renderMark,
}: Omit<TalkMapNodeProps, "spot" | "onOpenNode">) {
  const nameOf = (id: string) => nodes.get(id)?.name ?? id;
  const own = map.pairs.filter(pair => pair.a === node.id || pair.b === node.id);
  const partners = own.map(pair => nameOf(pair.a === node.id ? pair.b : pair.a));
  const recent = inOrder(
    messages.filter(
      message => message.at <= now && (message.from === node.id || message.to.includes(node.id))
    )
  )
    .slice(-RECENT)
    .reverse();
  const count = own.reduce((sum, pair) => sum + pairWeight(pair), 0);
  return (
    <div className="flex flex-col gap-2.5">
      <div className="flex items-center gap-2.5">
        <span className="grid size-7 shrink-0 place-items-center">{renderMark(node.id, 24)}</span>
        <span className="flex min-w-0 flex-1 flex-col">
          <span className="truncate font-medium text-fg-strong">{node.name}</span>
          {node.detail ? (
            <span className="truncate text-meta text-muted-foreground">{node.detail}</span>
          ) : null}
        </span>
        <Pill className="shrink-0" size="xs" tone={STATE_TONE[node.state]}>
          {node.stateText}
        </Pill>
      </div>
      {node.doing || partners.length > 0 ? (
        <p className="m-0 text-meta text-fg-2">
          {node.doing ??
            m.ui_trace_charts_talks_with({ names: namesText(partners, locale) }, { locale })}
        </p>
      ) : null}
      {recent.length > 0 ? (
        <ul className="m-0 flex list-none flex-col gap-1 border-t border-line-soft p-0 pt-2">
          {recent.map(message => {
            const sent = message.from === node.id;
            const Direction = sent ? ArrowRight : ArrowLeft;
            const other = sent ? message.to.map(nameOf) : [nameOf(message.from)];
            return (
              <li className="flex min-w-0 items-center gap-1.5 text-meta" key={message.seq}>
                <Direction aria-hidden="true" className="size-3 shrink-0 text-subtle" />
                <TalkKindIcon className="size-3" kind={message.kind} />
                <span className="max-w-24 shrink-0 truncate font-medium text-fg-2">
                  {namesText(other, locale)}
                </span>
                <span className="min-w-0 truncate text-muted-foreground">{message.headline}</span>
              </li>
            );
          })}
        </ul>
      ) : null}
      <span className="text-meta text-muted-foreground tabular-nums">
        {messageCountText(count, locale)}
      </span>
    </div>
  );
}

function NodeLabel({ node, spot }: Pick<TalkMapNodeProps, "node" | "spot">) {
  const urgent = node.state === "attention" || node.state === "failed";
  return (
    <span
      aria-hidden="true"
      className={cn(
        "pointer-events-none absolute left-1/2 flex w-max -translate-x-1/2 flex-col items-center rounded-xs bg-card px-1 text-meta leading-4 shadow-[0_0_6px_2px_var(--color-card)]",
        spot.labelAbove ? "bottom-full mb-1.5" : "top-full mt-1.5"
      )}
    >
      <span
        className={cn(
          "max-w-32 truncate @max-[520px]/map:max-w-16",
          spot.ring === 2 ? "text-fg-2" : "font-medium text-fg-strong"
        )}
        dir="auto"
      >
        {node.name}
      </span>
      {urgent ? (
        <span
          className={cn(
            "max-w-32 truncate text-micro @max-[520px]/map:hidden",
            node.state === "failed" ? "text-destructive" : "text-attn"
          )}
        >
          {node.stateText}
        </span>
      ) : null}
    </span>
  );
}

/** A participant on the map: its face, its name and its state. */
export function TalkMapNode({
  node,
  spot,
  map,
  renderMark,
  onOpenNode,
  ...card
}: TalkMapNodeProps) {
  const badge = BADGE[node.state];
  const Badge = badge?.icon;
  const urgent = node.state === "attention" || node.state === "failed";
  const dim = map.litNodes !== null && !map.litNodes.has(node.id);
  return (
    <div
      className={cn(
        "absolute top-0 left-0 transition-[transform,opacity] duration-slow ease-out",
        dim && "opacity-30",
        spot.ring === 0 ? "z-2" : "z-1"
      )}
      style={{
        width: spot.size,
        height: spot.size,
        transform: `translate(${spot.x - spot.size / 2}px, ${spot.y - spot.size / 2}px)`,
      }}
    >
      <div className="relative size-full animate-in duration-slow fade-in-0 zoom-in-90">
        {node.state === "working" ? (
          <span
            aria-hidden="true"
            className={cn(
              "absolute -inset-1.5 rounded-pill bg-brand/15",
              !map.reduced && "animate-pulse"
            )}
          />
        ) : null}
        <HoverCard>
          <HoverCardTrigger
            aria-label={[node.name, node.stateText, node.doing].filter(Boolean).join(", ")}
            className="pointer-events-auto relative grid size-full place-items-center rounded-lg text-fg-2 outline-none focus-visible:shadow-focus-ring"
            data-talk-node={node.id}
            onBlur={() => map.unpoint(node.id)}
            onClick={() => onOpenNode?.(node.id)}
            onFocus={() => map.point({ kind: "node", id: node.id })}
            onKeyDown={event => map.handleNodeKey(event, node.id)}
            onPointerEnter={() => map.point({ kind: "node", id: node.id })}
            onPointerLeave={() => map.unpoint(node.id)}
            ref={map.register(node.id)}
            render={<button type="button" />}
            tabIndex={node.id === map.nodeStop ? 0 : -1}
          >
            {renderMark(node.id, Math.round(spot.size * FACE_SHARE))}
          </HoverCardTrigger>
          <HoverCardContent align="center" className="w-72">
            <NodeCard map={map} node={node} renderMark={renderMark} {...card} />
          </HoverCardContent>
        </HoverCard>
        {urgent ? (
          <NodeOutline
            color={node.state === "failed" ? "var(--color-destructive)" : "var(--color-attn)"}
            size={spot.size}
            still={map.reduced}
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
        <NodeLabel node={node} spot={spot} />
      </div>
    </div>
  );
}
