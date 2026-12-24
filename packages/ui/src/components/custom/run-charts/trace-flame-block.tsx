import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/ui_trace_charts";
import type { KeyboardEvent, ReactNode } from "react";

import { cn } from "../../../lib/utils";
import { HoverCard, HoverCardContent, HoverCardTrigger } from "../../hover-card";
import { Pill } from "../pill";
import { formatChartLength } from "./shared/format";
import { axisPercent } from "./trace-axis-model";
import { FLAME_LANE_PX, ownTime, type FlameBlock, type FlameDomain } from "./trace-flame-model";
import { TraceMark } from "./trace-icons";
import { hasLength, spanEnd, type TraceNode } from "./trace-model";
import { hasOpenEdge, paintVars, tracePaint } from "./trace-paint";
import {
  nodeKindText,
  nodeLengthText,
  nodeName,
  TRACE_STATE_TEXT,
  TRACE_STATE_TONE,
} from "./trace-texts";

/** A block shows its name from this width, and its length from the second one. */
const NAME_MIN_PX = 40;
const LENGTH_MIN_PX = 150;

export interface TraceFlameBlockProps {
  block: FlameBlock;
  domain: FlameDomain;
  width: number;
  now: number;
  locale: Locale;
  mark?: ReactNode;
  zoomed: boolean;
  tabStop: boolean;
  registerBlock: (element: HTMLElement | null) => void;
  onZoom: (id: string) => void;
  onKeyDown: (event: KeyboardEvent<HTMLElement>, id: string) => void;
}

function BlockCard({ node, now, locale }: { node: TraceNode; now: number; locale: Locale }) {
  const kind = nodeKindText(node, locale);
  const own = node.kind === "turn" && node.children.length > 0 ? ownTime(node, now) : 0;
  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-start gap-2">
        <span className="flex min-w-0 flex-1 flex-col">
          <span className="font-medium wrap-anywhere text-fg-strong" dir="auto">
            {nodeName(node, locale)}
          </span>
          <span className="text-meta text-muted-foreground">
            {node.detail ? `${kind} · ${node.detail}` : kind}
          </span>
        </span>
        <Pill className="shrink-0" size="xs" tone={TRACE_STATE_TONE[node.state]}>
          {TRACE_STATE_TEXT[node.state]({}, { locale })}
        </Pill>
      </div>
      <dl className="m-0 flex flex-col gap-0.5 text-meta tabular-nums">
        <div className="flex justify-between gap-3">
          <dt className="text-muted-foreground">{m.ui_trace_charts_duration({}, { locale })}</dt>
          <dd className="m-0 font-medium text-fg">{nodeLengthText(node, now, locale)}</dd>
        </div>
        {own >= 1_000 ? (
          <div className="flex justify-between gap-3">
            <dt className="text-muted-foreground">{m.ui_trace_charts_own_time({}, { locale })}</dt>
            <dd className="m-0 font-medium text-fg">{formatChartLength(own, locale)}</dd>
          </div>
        ) : null}
      </dl>
      {node.error ? (
        <p className="m-0 text-meta wrap-anywhere text-destructive" dir="auto">
          {node.error}
        </p>
      ) : null}
    </div>
  );
}

/** One block of the flame, as wide as its time. */
export function TraceFlameBlock({
  block,
  domain,
  width,
  now,
  locale,
  mark,
  zoomed,
  tabStop,
  registerBlock,
  onZoom,
  onKeyDown,
}: TraceFlameBlockProps) {
  const { node, lane } = block;
  const end = spanEnd(node, now);
  const left = Math.max(0, axisPercent(domain, node.start));
  const right = Math.min(100, axisPercent(domain, end));
  const outside = right <= 0 || left >= 100;
  const pixels = ((right - left) / 100) * width;
  const length = nodeLengthText(node, now, locale);
  const running = node.state === "running";
  const state = TRACE_STATE_TEXT[node.state]({}, { locale });
  return (
    <HoverCard>
      <HoverCardTrigger
        aria-label={[nodeName(node, locale), state, length]
          .filter((part, index, parts) => part && parts.indexOf(part) === index)
          .join(", ")}
        aria-pressed={zoomed}
        className={cn(
          "absolute flex h-5 min-w-0.75 items-center gap-1.5 overflow-hidden rounded-xxs border-[0.5px] border-[var(--trace-edge)] px-1.5 text-left text-micro whitespace-nowrap text-fg-strong outline-none [background:var(--trace-fill)]",
          "transition-[left,width,opacity,border-color] duration-slow ease-out hover:border-[var(--trace-mark)] focus-visible:shadow-focus-inset",
          pixels < NAME_MIN_PX && "px-0",
          hasOpenEdge(node) && "border border-dashed",
          running && "progress-glint after:opacity-45",
          zoomed && "border-[var(--trace-mark)]",
          outside && "pointer-events-none opacity-0"
        )}
        data-kind={node.kind}
        data-state={node.state}
        data-trace-block=""
        onClick={() => onZoom(node.id)}
        onKeyDown={event => onKeyDown(event, node.id)}
        ref={registerBlock}
        render={<button type="button" />}
        style={{
          ...paintVars(tracePaint(node)),
          top: lane * FLAME_LANE_PX,
          left: `${Math.min(100, left)}%`,
          width: `${Math.max(0, right - left)}%`,
        }}
        tabIndex={tabStop ? 0 : -1}
      >
        {pixels >= NAME_MIN_PX ? (
          <>
            <span className="grid shrink-0 place-items-center">
              {node.kind === "turn" && mark ? mark : <TraceMark node={node} />}
            </span>
            <span className="min-w-0 flex-1 truncate" dir="auto">
              {nodeName(node, locale)}
            </span>
            {pixels >= LENGTH_MIN_PX && hasLength(node) ? (
              <span className="shrink-0 text-fg-2 tabular-nums">{length}</span>
            ) : null}
          </>
        ) : null}
      </HoverCardTrigger>
      <HoverCardContent className="w-65">
        <BlockCard locale={locale} node={node} now={now} />
      </HoverCardContent>
    </HoverCard>
  );
}
