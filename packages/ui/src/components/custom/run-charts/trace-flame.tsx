"use client";

/**
 * The calls of one turn below the turn, each as wide as the time it took.
 * Ported from the AffectUI component "agent-flame-graph", clean style. AffectUI owns the original and its licence.
 */
import * as m from "@compozy/i18n/messages/ui_trace_charts";
import { useLocale } from "@compozy/i18n/react";
import type { ComponentProps, ReactNode } from "react";

import { cn } from "../../../lib/utils";
import { Button } from "../../button";
import { useTraceFlame } from "./hooks/use-trace-flame";
import { formatChartLength } from "./shared/format";
import { axisPercent } from "./trace-axis-model";
import { TraceFlameBlock } from "./trace-flame-block";
import { flameHeight } from "./trace-flame-model";
import type { TraceTurn } from "./trace-types";

export interface TraceFlameProps extends Omit<ComponentProps<"section">, "children" | "color"> {
  turn: TraceTurn;
  /** CSS color of the participant that owns the turn. */
  color: string;
  /** Face of the participant, at most 14 px. */
  mark?: ReactNode;
  /** Epoch milliseconds of the shown moment. */
  now: number;
}

/** The calls of one turn. A block opens its own time range, and Escape shows the full turn again. */
export function TraceFlame({ turn, color, mark, now, className, ...props }: TraceFlameProps) {
  const locale = useLocale();
  const { measureRef, ...flame } = useTraceFlame({ turn, color, now });
  const details = turn.details ?? "ready";
  if (details !== "ready") {
    return (
      <p className={cn("m-0 text-small-body text-muted-foreground", className)}>
        {turn.detailsNote ??
          (details === "loading"
            ? m.ui_trace_charts_details_loading({}, { locale })
            : m.ui_trace_charts_details_unavailable({}, { locale }))}
      </p>
    );
  }
  const at = axisPercent(flame.domain, now);
  const zoomed = flame.zoomed !== null && flame.zoomed.kind !== "turn";
  return (
    <section
      aria-label={turn.label}
      className={cn("min-w-0 rounded-lg bg-card p-3 shadow-card", className)}
      data-slot="trace-flame"
      {...props}
    >
      <div className="relative min-w-0 overflow-hidden" ref={measureRef}>
        <div aria-hidden="true" className="pointer-events-none absolute inset-0">
          {flame.ticks.map(tick => (
            <span
              className="absolute inset-y-0 w-px bg-line-soft transition-[left] duration-slow ease-out"
              key={tick}
              style={{ left: `${(tick / flame.domain.range) * 100}%` }}
            >
              <span className="absolute top-0 left-1.5 text-micro leading-4 whitespace-nowrap text-muted-foreground tabular-nums">
                {tick === 0 ? "0" : formatChartLength(tick, locale)}
              </span>
            </span>
          ))}
        </div>
        <div className="relative mt-6" style={{ height: flameHeight(flame.lanes) }}>
          {flame.blocks.map(block => (
            <TraceFlameBlock
              block={block}
              domain={flame.domain}
              key={block.node.id}
              locale={locale}
              mark={mark}
              now={now}
              onKeyDown={flame.handleKeyDown}
              onZoom={flame.toggleZoom}
              registerBlock={flame.registerBlock(block.node.id)}
              tabStop={block.node.id === flame.tabStop}
              width={flame.width}
              zoomed={zoomed && block.node.id === flame.zoomed?.id}
            />
          ))}
        </div>
        {turn.state === "running" && at <= 100 ? (
          <span
            aria-hidden="true"
            className="pointer-events-none absolute top-5 bottom-0 w-px bg-fg-strong/45 transition-[left] duration-slow ease-out"
            style={{ left: `${at}%` }}
          >
            <span className="absolute top-0 -left-0.5 size-1.25 rounded-pill bg-brand" />
          </span>
        ) : null}
      </div>
      {zoomed ? (
        <Button className="mt-2" onClick={flame.resetZoom} size="sm" type="button" variant="quiet">
          {m.ui_trace_charts_full_turn({}, { locale })}
        </Button>
      ) : null}
    </section>
  );
}
