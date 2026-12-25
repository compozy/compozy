import * as m from "@compozy/i18n/messages/ui_content";
import { useLocale } from "@compozy/i18n/react";
/**
 * `breakdown` node: a whole split into parts, ported from AffectUI `compact-breakdown-clean.tsx`
 * and the `project-card-clean.tsx` ring arc. A stacked bar (`variant="bar"`) or a segmented
 * plain-SVG ring (`variant="ring"`), a total that shows the hovered part, and ranked rows with
 * `<1%` and `>99%` share guards. Parts use the neutral ink ramp unless they declare a tone.
 * Nothing counts up on first render.
 */
import { useState } from "react";

import { cn } from "../../../../lib/utils";
import {
  formatNumber,
  formatSharePercent,
  inkAt,
  isFiniteNumber,
  toneColorVar,
} from "../../chart/chart-format";
import { ringArcPath } from "../../chart/chart-geometry";
import type { BreakdownNode } from "../types";

const RING_SIZE = 76;
const RING_RADIUS = 30;
const MAX_ITEMS = 12;

interface BreakdownPart {
  key: string;
  label: string;
  value: number;
  color: string;
}

interface RingArc extends BreakdownPart {
  path: string;
}

function normalizeParts(items: BreakdownNode["props"]["items"]): BreakdownPart[] {
  const parts: BreakdownPart[] = [];
  for (const [index, item] of items.slice(0, MAX_ITEMS).entries()) {
    parts.push({
      key: `${index}:${item.label}`,
      label: item.label,
      value: isFiniteNumber(item.value) ? Math.max(0, item.value) : 0,
      color: toneColorVar(item.tone) ?? inkAt(index),
    });
  }
  return parts;
}

function ringArcs(parts: readonly BreakdownPart[], denom: number): RingArc[] {
  const visible = parts.filter(part => part.value > 0);
  const gap = visible.length > 1 ? Math.min(0.025, (1 / visible.length) * 0.25) : 0;
  let cursor = 0;
  const arcs: RingArc[] = [];
  for (const part of visible) {
    const share = part.value / denom;
    const start = cursor + gap / 2;
    const end = Math.max(start + 0.005, cursor + share - gap / 2);
    cursor += share;
    arcs.push({
      ...part,
      path: ringArcPath(start, Math.min(0.999, end), RING_RADIUS, RING_SIZE / 2),
    });
  }
  return arcs;
}

function BreakdownRing({
  arcs,
  active,
  onActivate,
  center,
}: {
  arcs: readonly RingArc[];
  active: string | null;
  onActivate: (key: string) => void;
  /** The share of the active part. Without one the ring is empty: the total stands beside it. */
  center: string | null;
}) {
  const full = arcs.length === 1;
  return (
    <div className="relative flex size-[76px] shrink-0 items-center justify-center">
      <svg
        aria-hidden="true"
        className="size-full overflow-visible"
        fill="none"
        viewBox={`0 0 ${RING_SIZE} ${RING_SIZE}`}
      >
        <circle
          cx={RING_SIZE / 2}
          cy={RING_SIZE / 2}
          r={RING_RADIUS}
          stroke="var(--color-viz-grid)"
          strokeWidth="6"
        />
        {arcs.map(arc => {
          const isActive = arc.key === active;
          const dim = active !== null && !isActive;
          return full ? (
            <circle
              className="cursor-pointer transition-opacity duration-150"
              cx={RING_SIZE / 2}
              cy={RING_SIZE / 2}
              key={arc.key}
              onPointerEnter={() => onActivate(arc.key)}
              opacity={dim ? 0.3 : 1}
              r={RING_RADIUS}
              stroke={arc.color}
              strokeLinecap="round"
              strokeWidth={isActive ? 7.5 : 6}
            />
          ) : (
            <path
              className="cursor-pointer transition-opacity duration-150"
              d={arc.path}
              key={arc.key}
              onPointerEnter={() => onActivate(arc.key)}
              opacity={dim ? 0.3 : 1}
              stroke={arc.color}
              strokeLinecap="round"
              strokeWidth={isActive ? 7.5 : 6}
            />
          );
        })}
      </svg>
      {center === null ? null : (
        <span className="pointer-events-none absolute text-transcript-caption font-medium text-fg-strong">
          {center}
        </span>
      )}
    </div>
  );
}

function BreakdownBar({
  parts,
  denom,
  active,
  onActivate,
}: {
  parts: readonly BreakdownPart[];
  denom: number;
  active: string | null;
  onActivate: (key: string) => void;
}) {
  const last = parts.length - 1;
  return (
    <div aria-hidden="true" className="flex h-2 w-full gap-0.5 rounded-full bg-surface-2/60">
      {parts.map((part, position) => {
        const share = (part.value / denom) * 100;
        if (share <= 0.05) return null;
        const isActive = part.key === active;
        return (
          <span
            className={cn(
              "h-full min-w-[3px] basis-0 cursor-pointer transition-[opacity,transform] duration-150",
              position === 0 && "rounded-l-full",
              position === last && "rounded-r-full",
              position > 0 && position < last && "rounded-[1.5px]",
              active !== null && !isActive && "opacity-30",
              isActive && "scale-y-125"
            )}
            key={part.key}
            onPointerEnter={() => onActivate(part.key)}
            style={{ flexGrow: share, background: part.color }}
          />
        );
      })}
    </div>
  );
}

export function BreakdownNodeView({
  items,
  total: declaredTotal,
  format,
  variant = "bar",
}: BreakdownNode["props"]) {
  const locale = useLocale();
  const [active, setActive] = useState<string | null>(null);
  const parts = normalizeParts(items);
  if (parts.length === 0) return null;

  const sum = parts.reduce((acc, part) => acc + part.value, 0);
  const total = isFiniteNumber(declaredTotal) && declaredTotal > 0 ? declaredTotal : sum;
  const denom = Math.max(total, sum, 0.0001);
  const ranked = [...parts].sort((a, b) => b.value - a.value);
  const activePart = active ? (parts.find(part => part.key === active) ?? null) : null;
  const activeShare = activePart ? (activePart.value / denom) * 100 : null;
  const fmt = (value: number) => formatNumber(value, format ?? "number", false, locale);
  const arcs = variant === "ring" ? ringArcs(parts, denom) : [];

  return (
    <div
      className="flex min-w-0 flex-col gap-3.5 tabular-nums"
      data-slot="component-block-breakdown"
      onPointerLeave={() => setActive(null)}
    >
      <div className="flex items-center justify-between gap-4">
        <div className="min-w-0 flex-1">
          <span className="text-kpi-value leading-7 font-semibold tracking-tight text-fg-strong">
            {fmt(activePart ? activePart.value : total)}
          </span>
          <p className="m-0 mt-0.5 flex items-center gap-1.5 text-meta leading-4 text-muted-foreground">
            {activePart && activeShare !== null ? (
              <>
                <span
                  aria-hidden="true"
                  className="size-2 shrink-0 rounded-[2px]"
                  style={{ background: activePart.color }}
                />
                <span className="truncate font-medium text-fg">{activePart.label}</span>
                <span className="shrink-0 text-subtle">· {formatSharePercent(activeShare)}</span>
              </>
            ) : (
              <span className="truncate">{m.ui_content_total({}, { locale })}</span>
            )}
          </p>
        </div>
        {variant === "ring" ? (
          <BreakdownRing
            active={active}
            arcs={arcs}
            center={activeShare !== null ? formatSharePercent(activeShare) : null}
            onActivate={setActive}
          />
        ) : null}
      </div>

      {variant === "bar" ? (
        <BreakdownBar active={active} denom={denom} onActivate={setActive} parts={parts} />
      ) : null}

      <ul className="m-0 grid list-none divide-y divide-line-soft border-y border-line-soft p-0">
        {ranked.map(part => {
          const isActive = part.key === active;
          return (
            <li
              className={cn(
                "flex min-h-9 cursor-default items-center gap-2.5 py-1.5 transition-[background-color,opacity] duration-150",
                isActive && "bg-surface-2/70",
                active !== null && !isActive && "opacity-45"
              )}
              key={part.key}
              onPointerEnter={() => setActive(part.key)}
            >
              <span
                aria-hidden="true"
                className="size-2 shrink-0 rounded-[2px]"
                style={{ background: part.color }}
              />
              <span className="min-w-0 flex-1 truncate text-small-body text-fg">{part.label}</span>
              <span className="shrink-0 text-small-body font-medium text-fg-strong tabular-nums">
                {fmt(part.value)}
              </span>
              <span className="w-10 shrink-0 text-right text-meta text-subtle tabular-nums">
                {formatSharePercent((part.value / denom) * 100)}
              </span>
            </li>
          );
        })}
      </ul>
    </div>
  );
}
