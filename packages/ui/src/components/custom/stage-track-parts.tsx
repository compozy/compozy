"use client";
import { useLocale } from "@compozy/i18n/react";

import type { KeyboardEvent } from "react";

import { Check } from "../../icons";
import { cn } from "../../lib/utils";
import { StateGlyph, type StateGlyphState } from "./state-glyph";
import {
  STAGE_STATUS_LABEL,
  type StageTrackStage,
  type StageTrackStatus,
} from "./stage-track-geometry";

const STATUS_TO_GLYPH: Record<StageTrackStatus, StateGlyphState> = {
  queued: "queued",
  running: "running",
  attention: "attention",
  done: "done",
  failed: "failed",
};

/**
 * Circular health badge ported from AffectUI `agent-roadmap-clean.tsx` (`HealthIcon`).
 * Calm neutral chrome by default; signal color appears only on `attention` or `failed`.
 */
function StageNodeBadge({
  status,
  selected,
  highlighted,
}: {
  status: StageTrackStatus;
  selected: boolean;
  highlighted: boolean;
}) {
  if (status === "queued") {
    return (
      <span
        aria-hidden="true"
        className={cn(
          "grid size-6 place-items-center rounded-pill bg-canvas transition-colors duration-fast",
          selected && "bg-selected"
        )}
      >
        <span
          className={cn(
            "size-2.5 rounded-pill border-[1.5px] bg-canvas transition-colors duration-fast",
            selected || highlighted ? "border-fg-2" : "border-line-strong"
          )}
        />
      </span>
    );
  }

  if (status === "done") {
    return (
      <span
        aria-hidden="true"
        className={cn(
          "grid size-6 place-items-center rounded-pill border transition-colors duration-fast",
          selected
            ? "border-fg-2 bg-selected text-fg-strong"
            : highlighted
              ? "border-fg-2 bg-surface-2 text-fg-strong"
              : "border-line-strong bg-surface-2 text-fg-2"
        )}
      >
        <Check className="size-3 stroke-[2.25]" />
      </span>
    );
  }

  return (
    <span
      aria-hidden="true"
      className={cn(
        "grid size-6 place-items-center rounded-pill border bg-canvas transition-colors duration-fast",
        selected
          ? "border-fg-2 bg-selected"
          : status === "running" || highlighted
            ? "border-fg-2 bg-canvas"
            : "border-line-strong bg-canvas"
      )}
    >
      <StateGlyph size="sm" state={STATUS_TO_GLYPH[status]} still={status !== "running"} />
    </span>
  );
}

/**
 * Continuous horizontal progress rail behind the stage badges, ported from
 * AffectUI `agent-roadmap-clean.tsx`. Solid fill marks completed stages; softer fill
 * extends through active stages without coloring queued future steps.
 */
export function StageProgressRail({ stages }: { stages: readonly StageTrackStage[] }) {
  const count = stages.length;
  if (count <= 1) return null;

  const segments = count - 1;
  let lastDoneIndex = -1;
  let lastActiveIndex = -1;

  stages.forEach((stage, index) => {
    if (stage.status === "done") lastDoneIndex = index;
    if (stage.status !== "queued") lastActiveIndex = index;
  });

  const insetPct = 50 / count;
  const donePct = lastDoneIndex > 0 ? Math.min(100, (lastDoneIndex / segments) * 100) : 0;
  const activePct = lastActiveIndex > 0 ? Math.min(100, (lastActiveIndex / segments) * 100) : 0;

  return (
    <div
      aria-hidden="true"
      className="pointer-events-none absolute top-[16px] h-1 rounded-pill bg-surface-2"
      data-slot="stage-track-bar"
      style={{ left: `${insetPct}%`, right: `${insetPct}%` }}
    >
      {activePct > 0 ? (
        <span
          className="absolute inset-y-0 left-0 rounded-pill bg-indicator/55 transition-[width] duration-base ease-out motion-reduce:transition-none"
          style={{ width: `${activePct}%` }}
        />
      ) : null}
      {donePct > 0 ? (
        <span
          className="absolute inset-y-0 left-0 rounded-pill bg-fg-2 transition-[width] duration-base ease-out motion-reduce:transition-none"
          style={{ width: `${donePct}%` }}
        />
      ) : null}
    </div>
  );
}

export interface StageNodeButtonProps {
  stage: StageTrackStage;
  selected: boolean;
  highlighted: boolean;
  dimmed: boolean;
  showMeta: boolean;
  tabIndex: number;
  buttonRef: (el: HTMLButtonElement | null) => void;
  onSelect: () => void;
  onHoverChange: (hovered: boolean) => void;
  onKeyDown: (event: KeyboardEvent<HTMLButtonElement>) => void;
}

const DIMMED_CLASS = "opacity-55";

/** One stage node on the continuous roadmap rail: circular health badge + readable label. */
export function StageNodeButton({
  stage,
  selected,
  highlighted,
  dimmed,
  showMeta,
  tabIndex,
  buttonRef,
  onSelect,
  onHoverChange,
  onKeyDown,
}: StageNodeButtonProps) {
  const locale = useLocale();
  const isCurrent =
    stage.status === "running" || stage.status === "attention" || stage.status === "failed";

  return (
    <button
      aria-label={`${stage.label}: ${STAGE_STATUS_LABEL[stage.status]({}, { locale })}`}
      aria-pressed={selected}
      className={cn(
        "group relative z-10 flex min-h-12 min-w-0 flex-col items-center gap-2 rounded-md px-0.5 py-1.5 text-center outline-none",
        "transition-colors duration-fast ease-out hover:bg-surface-2/60 focus-visible:shadow-focus-ring motion-reduce:transition-none",
        selected && "bg-selected/70 hover:bg-selected/70"
      )}
      data-slot="stage-track-node"
      data-stage-id={stage.id}
      data-status={stage.status}
      onBlur={() => onHoverChange(false)}
      onClick={onSelect}
      onFocus={() => onHoverChange(true)}
      onKeyDown={onKeyDown}
      onMouseEnter={() => onHoverChange(true)}
      onMouseLeave={() => onHoverChange(false)}
      ref={buttonRef}
      tabIndex={tabIndex}
      type="button"
    >
      {/* The plate stays opaque when the badge dims, so the rail never shows through it. */}
      <span aria-hidden="true" className="rounded-pill bg-canvas">
        <span className={cn("block", dimmed && DIMMED_CLASS)}>
          <StageNodeBadge highlighted={highlighted} selected={selected} status={stage.status} />
        </span>
      </span>

      <span
        className={cn(
          "text-xs leading-tight text-balance transition-colors duration-fast @min-[26rem]/stage-track:text-meta",
          selected || isCurrent
            ? "font-medium text-fg-strong"
            : stage.status === "done"
              ? "text-fg-2 group-hover:text-fg-strong"
              : "text-subtle group-hover:text-fg",
          dimmed && DIMMED_CLASS
        )}
      >
        {stage.label}
      </span>

      {showMeta && stage.meta ? (
        <span
          className={cn(
            "font-mono text-mono-id leading-none text-subtle tabular-nums",
            dimmed && DIMMED_CLASS
          )}
        >
          {stage.meta}
        </span>
      ) : null}
    </button>
  );
}
