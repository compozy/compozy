/**
 * AffectUI `compact-breakdown-clean.tsx` + `project-card-clean.tsx` `arc()` port.
 *
 * Shows a whole split into its parts as a stacked bar (`variant="bar"`) or segmented ring
 * (`variant="ring"`), paired with a big total (which swaps to the hovered part's value),
 * optional delta badge (`goodWhen`), and a ranked list with `<1%`/`>99%` share guards.
 * Zero count-from-zero animation on mount; cross-links hover between chart and rows.
 */
import { useMemo, useState } from "react";

import { cn } from "@compozy/ui";

import type { BreakdownNode } from "../types";
import { ringArcPath } from "./chart-helpers";
import {
  VIZ_INK_RAMP,
  computeDeltaFromPrevious,
  formatMetricValue,
  formatSharePercent,
  isFiniteNumber,
  safeFormat,
  toneColorVar,
} from "./format";

export function BreakdownNodeView({
  items,
  total: declaredTotal,
  totalLabel = "Total",
  previous,
  delta,
  goodWhen = "up",
  format = "number",
  unit,
  variant = "bar",
  caption,
}: BreakdownNode["props"]) {
  const [activeKey, setActiveKey] = useState<string | null>(null);

  const normalized = useMemo(() => {
    return items.map((item, index) => {
      const value = isFiniteNumber(item.value) ? Math.max(0, item.value) : 0;
      const color =
        toneColorVar(item.tone) ?? VIZ_INK_RAMP[index % VIZ_INK_RAMP.length]!;
      return {
        key: item.id ?? `${item.label}-${index}`,
        label: item.label,
        value,
        color,
      };
    });
  }, [items]);

  const computedSum = normalized.reduce((sum, item) => sum + item.value, 0);
  const total =
    isFiniteNumber(declaredTotal) && declaredTotal > 0 ? declaredTotal : computedSum;
  const denom = Math.max(total, computedSum, 0.0001);

  const ranked = useMemo(
    () => [...normalized].sort((a, b) => b.value - a.value),
    [normalized]
  );

  const activeItem = activeKey ? normalized.find(i => i.key === activeKey) ?? null : null;
  const fmt = (n: number) => safeFormat(v => formatMetricValue(v, format, { unit }), n);

  const computedDelta =
    isFiniteNumber(delta)
      ? {
          direction: delta > 0 ? ("up" as const) : delta < 0 ? ("down" as const) : ("flat" as const),
          text: `${Math.abs(delta).toLocaleString("en-US", { maximumFractionDigits: 1 })}%`,
          good:
            delta === 0
              ? null
              : (delta > 0) === (goodWhen === "up"),
        }
      : isFiniteNumber(previous)
        ? computeDeltaFromPrevious(total, previous, format, goodWhen)
        : null;

  const displayValue = activeItem ? activeItem.value : total;
  const activeShare = activeItem ? (activeItem.value / denom) * 100 : null;

  // Ring geometry (AffectUI `project-card-clean.tsx` `arc()`).
  const RING_SIZE = 76;
  const RING_RADIUS = 30;
  const visibleForRing = normalized.filter(i => i.value > 0);
  const ringGap =
    visibleForRing.length > 1 ? Math.min(0.025, (1 / visibleForRing.length) * 0.25) : 0;
  let ringCursor = 0;
  const ringArcs = visibleForRing.map(item => {
    const share = item.value / denom;
    const start = ringCursor + ringGap / 2;
    const end = Math.max(start + 0.005, ringCursor + share - ringGap / 2);
    ringCursor += share;
    return {
      ...item,
      path: ringArcPath(start, Math.min(0.999, end), RING_RADIUS, RING_SIZE / 2),
      full: visibleForRing.length === 1,
    };
  });

  if (normalized.length === 0) return null;

  return (
    <div
      className="flex min-w-0 flex-col gap-3.5 tabular-nums"
      data-slot="component-block-breakdown"
      onPointerLeave={() => setActiveKey(null)}
    >
      {/* Top summary: figure + delta + ring (when variant="ring") */}
      <div className="flex items-center justify-between gap-4">
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-metric leading-7 font-medium tracking-tight text-fg-strong">
              {fmt(displayValue)}
            </span>
            {computedDelta && !activeItem ? (
              <span
                className={cn(
                  "inline-flex h-5 items-center gap-1 rounded-xxs px-1.5 text-badge font-medium",
                  computedDelta.good === true
                    ? "bg-success-tint text-success"
                    : computedDelta.good === false
                      ? "bg-destructive-tint text-destructive"
                      : "bg-neutral-tint text-muted-foreground"
                )}
              >
                {computedDelta.direction !== "flat" ? (
                  <svg
                    aria-hidden="true"
                    className="size-2 shrink-0"
                    style={
                      computedDelta.direction === "down"
                        ? { transform: "scaleY(-1)" }
                        : undefined
                    }
                    viewBox="0 0 8 8"
                  >
                    <path d="M4 1.2 7.2 6.4H.8L4 1.2Z" fill="currentColor" />
                  </svg>
                ) : null}
                <span>{computedDelta.text}</span>
              </span>
            ) : null}
          </div>
          <p className="m-0 mt-0.5 flex items-center gap-1.5 text-meta leading-4 text-muted-foreground">
            {activeItem && activeShare !== null ? (
              <>
                <span
                  aria-hidden="true"
                  className="size-2 shrink-0 rounded-[2px]"
                  style={{ background: activeItem.color }}
                />
                <span className="truncate font-medium text-fg">{activeItem.label}</span>
                <span className="shrink-0 text-subtle">· {formatSharePercent(activeShare)}</span>
              </>
            ) : (
              <span className="truncate">{caption ?? totalLabel}</span>
            )}
          </p>
        </div>

        {variant === "ring" ? (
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
              {ringArcs.map(seg => {
                const isActive = seg.key === activeKey;
                const isDim = activeKey !== null && !isActive;
                return seg.full ? (
                  <circle
                    className="cursor-pointer transition-opacity duration-150"
                    cx={RING_SIZE / 2}
                    cy={RING_SIZE / 2}
                    key={seg.key}
                    onPointerEnter={() => setActiveKey(seg.key)}
                    opacity={isDim ? 0.3 : 1}
                    r={RING_RADIUS}
                    stroke={seg.color}
                    strokeLinecap="round"
                    strokeWidth={isActive ? 7.5 : 6}
                  />
                ) : (
                  <path
                    className="cursor-pointer transition-opacity duration-150"
                    d={seg.path}
                    key={seg.key}
                    onPointerEnter={() => setActiveKey(seg.key)}
                    opacity={isDim ? 0.3 : 1}
                    stroke={seg.color}
                    strokeLinecap="round"
                    strokeWidth={isActive ? 7.5 : 6}
                  />
                );
              })}
            </svg>
            <span className="pointer-events-none absolute text-transcript-caption font-medium text-fg-strong">
              {activeShare !== null
                ? formatSharePercent(activeShare)
                : `${visibleForRing.length}`}
            </span>
          </div>
        ) : null}
      </div>

      {/* Horizontal stacked bar (when variant="bar") */}
      {variant === "bar" ? (
        <div
          aria-hidden="true"
          className="flex h-2 w-full gap-0.5 rounded-full bg-surface-2/60"
        >
          {normalized.map((item, idx) => {
            const share = (item.value / denom) * 100;
            if (share <= 0.05) return null;
            const isActive = item.key === activeKey;
            const isDim = activeKey !== null && !isActive;
            return (
              <span
                className={cn(
                  "h-full min-w-[3px] basis-0 cursor-pointer transition-[opacity,transform] duration-150",
                  idx === 0 && "rounded-l-full",
                  idx === normalized.length - 1 && "rounded-r-full",
                  idx > 0 && idx < normalized.length - 1 && "rounded-[1.5px]",
                  isDim && "opacity-30",
                  isActive && "scale-y-125"
                )}
                key={item.key}
                onPointerEnter={() => setActiveKey(item.key)}
                style={{ flexGrow: share, background: item.color }}
              />
            );
          })}
        </div>
      ) : null}

      {/* Ranked list under hairline rows */}
      <ul className="m-0 grid list-none divide-y divide-line-soft border-y border-line-soft p-0">
        {ranked.map(item => {
          const share = (item.value / denom) * 100;
          const isActive = item.key === activeKey;
          const isDim = activeKey !== null && !isActive;
          return (
            <li
              className={cn(
                "-mx-2 flex min-h-9 cursor-default items-center gap-2.5 rounded-sm px-2 py-1.5 transition-[background-color,opacity] duration-150",
                isActive && "bg-surface-2/70",
                isDim && "opacity-45"
              )}
              key={item.key}
              onBlur={() => setActiveKey(null)}
              onFocus={() => setActiveKey(item.key)}
              onPointerEnter={() => setActiveKey(item.key)}
              tabIndex={0}
            >
              <span
                aria-hidden="true"
                className="size-2 shrink-0 rounded-[2px]"
                style={{ background: item.color }}
              />
              <span className="min-w-0 flex-1 truncate text-small-body text-fg">
                {item.label}
              </span>
              <span className="shrink-0 text-small-body font-medium text-fg-strong tabular-nums">
                {fmt(item.value)}
              </span>
              <span className="w-10 shrink-0 text-right text-meta text-subtle tabular-nums">
                {formatSharePercent(share)}
              </span>
            </li>
          );
        })}
      </ul>
    </div>
  );
}
