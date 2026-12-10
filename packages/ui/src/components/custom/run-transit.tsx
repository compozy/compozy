"use client";

import type { ReactNode } from "react";

import { ArrowRight, Check } from "../../icons";
import { cn } from "../../lib/utils";
import { Button } from "../button";
import { StateGlyph } from "./state-glyph";

export type RunTransitStatus = "running" | "waiting" | "done" | "failed";

export interface RunTransitEnd {
  /** Primary readable label (for example `"Combined work"` or `"Pull request #418"`). */
  code: string;
  /** Optional quiet sub-label underneath. */
  label?: string;
}

export interface RunTransitProps {
  /** Optional sentence-case heading above the bar. */
  title?: string;
  /** Optional accessory beside the title (for example a `HelpTip`). */
  headerAccessory?: ReactNode;
  from: RunTransitEnd;
  to: RunTransitEnd;
  /** Progress from 0 to 1. */
  progress: number;
  status: RunTransitStatus;
  /** Concise status pill between endpoints (for example `"Checks running"` or `"Merged"`). */
  badge: string;
  /** Optional button on the header row (for example `"Open PR"`). */
  actionLabel?: string;
  onAction?: () => void;
  className?: string;
}

/**
 * Origin-to-destination progress bar ported from AffectUI `run-transit-clean.tsx` and
 * `decision-pipeline-clean.tsx`. Flat calm card surface (`bg-canvas-soft`), generous padding,
 * and semantic status strictly in one small glyph.
 */
export function RunTransit({
  title = "Merge readiness",
  headerAccessory,
  from,
  to,
  progress,
  status,
  badge,
  actionLabel,
  onAction,
  className,
}: RunTransitProps) {
  const clamped =
    status === "done" ? 1 : Math.max(0, Math.min(1, Number.isFinite(progress) ? progress : 0));
  const pct = Math.round(clamped * 100);

  return (
    <section
      aria-label={title}
      className={cn("flex min-w-0 flex-col gap-3", className)}
      data-slot="run-transit"
      data-status={status}
    >
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-1">
          {title ? (
            <h3 className="m-0 text-meta font-medium text-muted-foreground">{title}</h3>
          ) : null}
          {headerAccessory}
        </div>
        {actionLabel && onAction ? (
          <Button onClick={onAction} size="xs" type="button" variant="quiet">
            <span>{actionLabel}</span>
            <ArrowRight aria-hidden="true" className="size-3" />
          </Button>
        ) : null}
      </div>

      <div className="flex flex-col gap-3.5 rounded-lg border border-line bg-canvas-soft p-4">
        <div className="grid grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)] items-center gap-2.5">
          <div className="flex min-w-0 flex-col gap-0.5">
            <span className="truncate text-small-body font-medium text-fg-strong">{from.code}</span>
            {from.label ? <span className="truncate text-xs text-subtle">{from.label}</span> : null}
          </div>

          <span className="inline-flex shrink-0 items-center gap-1.5 rounded-pill border border-line bg-canvas px-2.5 py-1 text-xs font-medium text-fg tabular-nums">
            {status === "done" ? (
              <Check aria-hidden="true" className="size-3 text-fg-2" />
            ) : status === "failed" ? (
              <StateGlyph size="sm" state="failed" still />
            ) : status === "waiting" ? (
              <StateGlyph size="sm" state="attention" still />
            ) : (
              <StateGlyph size="sm" state="running" />
            )}
            <span>{badge}</span>
          </span>

          <div className="flex min-w-0 flex-col gap-0.5 text-right">
            <span className="truncate text-small-body font-medium text-fg-strong">{to.code}</span>
            {to.label ? <span className="truncate text-xs text-subtle">{to.label}</span> : null}
          </div>
        </div>

        <div
          aria-label={`${from.code} to ${to.code}: ${badge} (${pct}%)`}
          aria-valuemax={100}
          aria-valuemin={0}
          aria-valuenow={pct}
          className="relative h-2 w-full overflow-hidden rounded-pill bg-surface-2"
          role="progressbar"
        >
          <span
            className={cn(
              "block h-full origin-left rounded-pill bg-fg-2 transition-transform duration-base ease-out motion-reduce:transition-none",
              status === "running" && "animate-pulse motion-reduce:animate-none"
            )}
            style={{ transform: `scaleX(${Math.max(clamped, clamped > 0 ? 0.04 : 0)})` }}
          />
        </div>
      </div>
    </section>
  );
}
