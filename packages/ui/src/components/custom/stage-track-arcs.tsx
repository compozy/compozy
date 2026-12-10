"use client";

import { RotateCcw, X } from "../../icons";
import { cn } from "../../lib/utils";
import { Button } from "../button";
import {
  STAGE_ARC_VIEW_W,
  type StageArcGeometry,
  type StageTrackLoop,
  type StageTrackStage,
} from "./stage-track-geometry";
import { STAGE_STATUS_LABEL } from "./stage-track-parts";

function keyedReasons(loopId: string, reasons: readonly string[]): { key: string; text: string }[] {
  const seen = new Map<string, number>();
  return reasons.map(text => {
    const count = (seen.get(text) ?? 0) + 1;
    seen.set(text, count);
    return { key: `${loopId}:${text}:${count}`, text };
  });
}

function fixCountLabel(count: number): string {
  return count === 1 ? "1 fix" : `${count} fixes`;
}

export interface StageArcStripProps {
  arcs: readonly StageArcGeometry[];
  heightPx: number;
  activeStageId: string | null;
  activeLoopId: string | null;
  selectedLoopId: string | null;
  stageLabelById: ReadonlyMap<string, string>;
  onSelectLoop: (loopId: string) => void;
  onHoverLoop: (loopId: string | null) => void;
}

/** Single neutral return arc underneath the rail. Never red, never stacked. */
export function StageArcStrip({
  arcs,
  heightPx,
  activeStageId,
  activeLoopId,
  selectedLoopId,
  stageLabelById,
  onSelectLoop,
  onHoverLoop,
}: StageArcStripProps) {
  if (arcs.length === 0) return null;

  return (
    <div
      className="relative mt-0.5 w-full"
      data-slot="stage-track-arcs"
      style={{ height: heightPx }}
    >
      <svg
        aria-hidden="true"
        className="pointer-events-none absolute inset-0 h-full w-full overflow-visible"
        preserveAspectRatio="none"
        viewBox={`0 0 ${STAGE_ARC_VIEW_W} ${heightPx}`}
      >
        {arcs.map(arc => {
          const lit =
            activeLoopId === arc.loop.id ||
            (activeStageId !== null &&
              arc.foldedLoops.some(
                item => item.from === activeStageId || item.to === activeStageId
              ));
          const strokeClass = lit ? "stroke-fg-2" : "stroke-line-strong";
          return (
            <g data-loop-id={arc.loop.id} key={arc.loop.id}>
              <path
                className={cn("fill-none transition-colors duration-fast", strokeClass)}
                d={arc.path}
                strokeWidth={lit ? 1.5 : 1.25}
                vectorEffect="non-scaling-stroke"
              />
              <path
                className={cn("fill-none transition-colors duration-fast", strokeClass)}
                d={arc.headPath}
                strokeLinecap="round"
                strokeLinejoin="round"
                strokeWidth={lit ? 1.5 : 1.25}
                vectorEffect="non-scaling-stroke"
              />
            </g>
          );
        })}
      </svg>

      {arcs.map(arc => {
        const selected = selectedLoopId === arc.loop.id;
        const lit =
          selected ||
          activeLoopId === arc.loop.id ||
          (activeStageId !== null &&
            arc.foldedLoops.some(item => item.from === activeStageId || item.to === activeStageId));
        const fromName = stageLabelById.get(arc.loop.from) ?? arc.loop.from;
        const toName = stageLabelById.get(arc.loop.to) ?? arc.loop.to;
        const countLabel = fixCountLabel(arc.totalCount);
        const ariaText =
          arc.foldedLoops.length > 1
            ? `${countLabel} across ${arc.foldedLoops.length} stages, latest from ${fromName} to ${toName}`
            : `Sent back from ${fromName} to ${toName}, ${countLabel}`;

        return (
          <button
            aria-label={ariaText}
            aria-pressed={selected}
            className={cn(
              "absolute inline-flex h-5.5 -translate-x-1/2 -translate-y-1/2 items-center gap-1 rounded-pill border px-2 text-xs whitespace-nowrap tabular-nums outline-none",
              "transition-colors duration-fast ease-out focus-visible:shadow-focus-ring",
              selected
                ? "border-line-strong bg-selected font-medium text-fg-strong"
                : lit
                  ? "border-line-strong bg-surface-2 font-medium text-fg-strong"
                  : "border-line bg-canvas text-muted-foreground hover:bg-surface-2 hover:text-fg"
            )}
            data-loop-chip={arc.loop.id}
            key={arc.loop.id}
            onBlur={() => onHoverLoop(null)}
            onClick={() => onSelectLoop(arc.loop.id)}
            onFocus={() => onHoverLoop(arc.loop.id)}
            onMouseEnter={() => onHoverLoop(arc.loop.id)}
            onMouseLeave={() => onHoverLoop(null)}
            style={{ left: `${arc.chipLeftPct}%`, top: arc.chipTopPx }}
            type="button"
          >
            <RotateCcw aria-hidden="true" className="size-2.5 shrink-0" />
            <span>{countLabel}</span>
          </button>
        );
      })}
    </div>
  );
}

/**
 * Click-to-open detail card ported from AffectUI `agent-roadmap-clean.tsx`.
 * Hidden until a stage or the fix chip is selected; when multiple return loops are folded
 * into one chip, lists every loop cleanly inside the card.
 */
export function StageTrackDetail({
  stage,
  loops,
  stageLabelById,
  onClose,
}: {
  stage: StageTrackStage | null;
  loops: readonly StageTrackLoop[] | null;
  stageLabelById: ReadonlyMap<string, string>;
  onClose: () => void;
}) {
  if (loops && loops.length > 0) {
    return (
      <div
        className="mt-2 flex items-start justify-between gap-3 rounded-lg border border-line bg-canvas-soft p-3.5 text-small-body text-fg"
        data-slot="stage-track-detail"
        role="status"
      >
        <div className="flex min-w-0 flex-1 flex-col gap-3">
          {loops.map(loop => {
            const fromName = stageLabelById.get(loop.from) ?? loop.from;
            const toName = stageLabelById.get(loop.to) ?? loop.to;
            return (
              <div className="flex flex-col gap-1.5" key={loop.id}>
                <div className="flex flex-wrap items-center gap-1.5">
                  <RotateCcw
                    aria-hidden="true"
                    className="size-3.5 shrink-0 text-muted-foreground"
                  />
                  <span className="font-medium text-fg-strong">
                    Sent back from {fromName} to {toName}
                  </span>
                  <span className="text-meta text-subtle tabular-nums">
                    · {fixCountLabel(loop.count)}
                  </span>
                </div>
                {loop.reasons && loop.reasons.length > 0 ? (
                  <ol className="m-0 flex list-decimal flex-col gap-1 pl-4 text-small-body text-muted-foreground">
                    {keyedReasons(loop.id, loop.reasons).map(item => (
                      <li className="leading-relaxed" key={item.key}>
                        {item.text}
                      </li>
                    ))}
                  </ol>
                ) : null}
              </div>
            );
          })}
        </div>
        <Button
          aria-label="Close fix history"
          className="shrink-0"
          onClick={onClose}
          size="icon-xs"
          type="button"
          variant="quiet"
        >
          <X aria-hidden="true" className="size-3.5" />
        </Button>
      </div>
    );
  }

  if (!stage) return null;

  return (
    <div
      className="mt-2 flex items-start justify-between gap-3 rounded-lg border border-line bg-canvas-soft p-3.5 text-small-body text-fg"
      data-slot="stage-track-detail"
      role="status"
    >
      <div className="flex min-w-0 flex-1 flex-col gap-1">
        <div className="flex flex-wrap items-baseline gap-x-2 gap-y-0.5">
          <span className="font-medium text-fg-strong">{stage.label}</span>
          <span className="text-meta text-muted-foreground">
            {STAGE_STATUS_LABEL[stage.status]}
          </span>
          {stage.duration ? (
            <span className="text-meta text-subtle tabular-nums">· {stage.duration}</span>
          ) : null}
        </div>
        {stage.detail ? (
          <p className="m-0 text-small-body leading-relaxed text-muted-foreground">
            {stage.detail}
          </p>
        ) : null}
      </div>
      <Button
        aria-label="Close stage detail"
        className="shrink-0"
        onClick={onClose}
        size="icon-xs"
        type="button"
        variant="quiet"
      >
        <X aria-hidden="true" className="size-3.5" />
      </Button>
    </div>
  );
}
