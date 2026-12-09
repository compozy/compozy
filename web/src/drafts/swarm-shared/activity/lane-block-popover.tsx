/**
 * Single turn block inside an Activity lane with its detail Popover.
 * Composes Compozy `Popover`, `StateGlyph`, `FeedClockTime`, `Button`, and `AgentAvatar`.
 * Working blocks show a live sheen in motion mode and a static running mark in reduced motion;
 * blocks too narrow for a readable label omit text cleanly (full text on hover, focus, and click);
 * blocks preceding a narrow `needs_you` flag apply `rightInsetPx` so text truncates cleanly before the flag.
 */
import "../swarm.css";

import { ArrowUpRight, MessageSquare } from "@compozy/ui/icons";
import type { CSSProperties, KeyboardEvent } from "react";

import {
  Button,
  Popover,
  PopoverContent,
  PopoverTrigger,
  StateGlyph,
  cn,
  toast,
  type StateGlyphState,
} from "@compozy/ui";

import { AgentAvatar } from "../../always-on-agents-shared/agent-avatar";
import { goToDraft } from "../go-to-state";
import type { SwarmLaneSpan, SwarmMember } from "../model";
import { FeedClockTime } from "../swarm-time";
import { formatSpanDuration, type AxisScale } from "./activity-axis";
import { SPAN_TONE_WORD, type VisibleLaneSpan } from "./activity-model";

export const NEEDS_YOU_FLAG_WIDTH_PX = 82;

const MIN_LABEL_PX = 54;
const MIN_LABEL_WITH_GLYPH_PX = 72;
const MIN_GLYPH_PX = 18;

export interface LaneBlockPopoverProps {
  span: VisibleLaneSpan;
  member: SwarmMember;
  scale: AxisScale;
  trackWidth: number;
  /** Extra right inset when an adjacent `needs_you` flag overhangs onto this block. */
  rightInsetPx?: number;
  popoverSide: "top" | "bottom";
  /** `"live"` runs the neutral working sheen; `"still"` freezes motion and shows a static running mark. */
  motionMode: "live" | "still";
  tabIndex: 0 | -1;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onKeyDown: (event: KeyboardEvent<HTMLButtonElement>, span: VisibleLaneSpan) => void;
  onFocus: (id: string) => void;
  registerEl: (id: string, el: HTMLButtonElement | null) => void;
}

const STANDING_BY_HATCH_STYLE: CSSProperties = {
  backgroundImage:
    "repeating-linear-gradient(135deg, color-mix(in srgb, var(--color-fg) 8%, transparent) 0 1px, transparent 1px 7px)",
};

const TONE_GLYPH: Record<SwarmLaneSpan["tone"], StateGlyphState> = {
  working: "running",
  standing_by: "idle",
  waiting: "delegated",
  needs_you: "attention",
  failed: "failed",
};

function blockSurfaceClass(span: VisibleLaneSpan, motionMode: "live" | "still"): string {
  switch (span.tone) {
    case "working":
      if (span.isActiveAtPlayhead) {
        return motionMode === "live"
          ? "border-line-strong border-r-2 border-r-fg-2 bg-selected text-fg-strong hover:bg-selected"
          : "border-line-strong bg-selected text-fg-strong hover:bg-selected";
      }
      return "border-line bg-surface-2 text-fg-2 hover:border-line-strong hover:bg-selected hover:text-fg-strong";
    case "standing_by":
      return "border-line-soft bg-transparent text-subtle hover:border-line hover:text-muted-foreground";
    case "waiting":
      return "border-line-strong bg-canvas-soft text-muted-foreground hover:bg-surface-2 hover:text-fg";
    case "needs_you":
      return "border-attn/40 bg-attn-tint text-fg-strong hover:border-attn/60";
    case "failed":
      return "border-destructive/40 bg-destructive-tint text-destructive hover:border-destructive/60";
  }
}

export function LaneBlockPopover({
  span,
  member,
  scale,
  trackWidth,
  rightInsetPx = 0,
  popoverSide,
  motionMode,
  tabIndex,
  open,
  onOpenChange,
  onKeyDown,
  onFocus,
  registerEl,
}: LaneBlockPopoverProps) {
  const durationLabel = formatSpanDuration(span.toMs - span.fromMs);
  const blockPx = Math.max(
    0,
    scale.xPx(span.toMs, trackWidth) - scale.xPx(span.fromMs, trackWidth)
  );
  const effectivePx = Math.max(0, blockPx - rightInsetPx);

  const showSheen =
    span.tone === "working" && span.isActiveAtPlayhead && motionMode === "live";
  const showStaticRunningGlyph =
    span.tone === "working" &&
    span.isActiveAtPlayhead &&
    motionMode === "still" &&
    effectivePx >= MIN_GLYPH_PX;
  const showWaitingGlyph = span.tone === "waiting" && effectivePx >= MIN_GLYPH_PX;
  const showFailedGlyph = span.tone === "failed" && effectivePx >= MIN_GLYPH_PX;
  const hasLeadingGlyph = showStaticRunningGlyph || showWaitingGlyph || showFailedGlyph;
  const showLabel =
    span.tone !== "standing_by" &&
    span.tone !== "needs_you" &&
    effectivePx >= (hasLeadingGlyph ? MIN_LABEL_WITH_GLYPH_PX : MIN_LABEL_PX);

  const boxStyle: CSSProperties = {
    left: scale.left(span.fromMs),
    width: scale.width(span.fromMs, span.toMs),
    ...(rightInsetPx > 0 && span.tone !== "needs_you" ? { paddingRight: rightInsetPx + 4 } : undefined),
    ...(span.tone === "standing_by" ? STANDING_BY_HATCH_STYLE : undefined),
  };

  return (
    <Popover onOpenChange={onOpenChange} open={open}>
      <PopoverTrigger
        render={
          <button
            aria-label={`${member.name}: ${span.label}, ${SPAN_TONE_WORD[span.tone]}, ${durationLabel}`}
            className={cn(
              "group/block absolute top-1/2 flex h-6 -translate-y-1/2 items-center gap-1 overflow-hidden rounded-xs border text-left text-micro font-medium outline-none transition-colors duration-fast ease-out focus-visible:z-20 focus-visible:shadow-focus-ring",
              blockPx >= 24 ? "px-1.5" : "justify-center px-0",
              blockSurfaceClass(span, motionMode),
              span.tone === "needs_you" && "z-10 overflow-visible",
              open && "z-20 ring-1 ring-line-strong"
            )}
            data-block-id={span.id}
            data-slot="lane-block"
            data-tone={span.tone}
            onFocus={() => onFocus(span.id)}
            onKeyDown={event => onKeyDown(event, span)}
            ref={el => registerEl(span.id, el)}
            style={boxStyle}
            tabIndex={tabIndex}
            title={`${member.name}: ${span.label} (${SPAN_TONE_WORD[span.tone]}, ${durationLabel})`}
            type="button"
          />
        }
      >
        {showSheen ? (
          <span
            aria-hidden="true"
            className="swarm-running-sheen pointer-events-none absolute inset-y-0 left-0 w-1/2 bg-bar-fill"
          />
        ) : null}

        {showStaticRunningGlyph ? (
          <StateGlyph
            className="relative z-1 shrink-0"
            data-testid="lane-static-running-mark"
            size="sm"
            state="running"
            still
          />
        ) : null}
        {showWaitingGlyph ? (
          <StateGlyph className="relative z-1 shrink-0" size="sm" state="delegated" still />
        ) : null}
        {showFailedGlyph ? (
          <StateGlyph className="relative z-1 shrink-0" size="sm" state="failed" still />
        ) : null}

        {showLabel ? (
          <span className="relative z-1 min-w-0 truncate">{span.label}</span>
        ) : null}

        {span.tone === "needs_you" ? (
          <span
            aria-hidden="true"
            className="pointer-events-none absolute top-1/2 right-1 z-2 inline-flex h-5 -translate-y-1/2 items-center gap-1 rounded-xxs border border-attn/50 bg-elevated px-1.5 text-micro font-medium whitespace-nowrap text-attn shadow-card"
            data-slot="lane-needs-you-flag"
          >
            <StateGlyph size="sm" state="attention" still />
            Needs you
          </span>
        ) : null}
      </PopoverTrigger>

      <PopoverContent
        align="center"
        className="w-72 gap-2 p-3"
        data-testid={`lane-popover-${span.id}`}
        side={popoverSide}
        sideOffset={6}
      >
        <div className="flex items-center gap-2">
          <AgentAvatar
            appearance={{ avatar: "generated", seed: member.name }}
            label={member.name}
            quietIdle
            size={20}
            still
          />
          <span className="min-w-0 flex-1 truncate text-small-body font-medium text-fg-strong" title={member.name}>
            {member.name}
          </span>
          <span className="inline-flex shrink-0 items-center gap-1 text-micro text-muted-foreground tabular-nums">
            <StateGlyph
              size="sm"
              state={TONE_GLYPH[span.tone]}
              still={motionMode === "still" || !span.isActiveAtPlayhead}
            />
            {SPAN_TONE_WORD[span.tone]}
          </span>
        </div>

        <p className="m-0 text-small-body leading-snug text-fg">{span.label}</p>
        {member.statusLine && member.statusLine !== span.label ? (
          <p className="m-0 text-micro leading-snug text-muted-foreground">{member.statusLine}</p>
        ) : null}

        <div className="flex items-center gap-1.5 text-micro text-subtle tabular-nums">
          <FeedClockTime iso={span.fromIso} />
          <span aria-hidden="true">to</span>
          <FeedClockTime iso={span.toIso} />
          <span aria-hidden="true">·</span>
          <span>{durationLabel}</span>
        </div>

        {span.messageSeqs.length > 0 ? (
          <div className="flex flex-wrap items-center gap-1 border-t border-line-soft pt-2">
            <span className="mr-0.5 text-micro text-subtle">Messages</span>
            {span.messageSeqs.map(seq => (
              <button
                className="inline-flex items-center rounded-xxs bg-surface-2 px-1.5 py-0.5 font-mono text-mono-id text-brand-strong outline-none hover:bg-selected hover:underline focus-visible:shadow-focus-ring"
                key={seq}
                onClick={() => goToDraft("swarm-07-messages", "citation-jump")}
                type="button"
              >
                #{seq}
              </button>
            ))}
          </div>
        ) : null}

        <div className="flex items-center justify-between gap-2 border-t border-line-soft pt-2">
          <Button
            onClick={() => {
              onOpenChange(false);
              toast(`Opened conversation with ${member.name}.`);
            }}
            size="xs"
            type="button"
            variant="secondary"
          >
            <MessageSquare aria-hidden="true" className="size-3.5" />
            Open conversation
          </Button>
          {span.tone === "needs_you" ? (
            <Button
              onClick={() => goToDraft("swarm-05-overview", "needs-you-one")}
              size="xs"
              type="button"
              variant="quiet"
            >
              Answer
              <ArrowUpRight aria-hidden="true" className="size-3.5" />
            </Button>
          ) : null}
        </div>
      </PopoverContent>
    </Popover>
  );
}
