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
  type ComputedDelta,
  formatMetricValue,
  formatSharePercent,
  isFiniteNumber,
  safeFormat,
  toneColorVar,
} from "./format";

type BreakdownProps = BreakdownNode["props"];

interface BreakdownItem {
  key: string;
  label: string;
  value: number;
  color: string;
}

interface RingArc extends BreakdownItem {
  path: string;
  full: boolean;
}

// Ring geometry (AffectUI `project-card-clean.tsx` `arc()`).
const RING_SIZE = 76;
const RING_RADIUS = 30;

function normalizeItems(items: BreakdownProps["items"]): BreakdownItem[] {
  return items.map((item, index) => {
    const value = isFiniteNumber(item.value) ? Math.max(0, item.value) : 0;
    const color = toneColorVar(item.tone) ?? VIZ_INK_RAMP[index % VIZ_INK_RAMP.length]!;
    return {
      key: item.id ?? `${item.label}-${index}`,
      label: item.label,
      value,
      color,
    };
  });
}

function resolveTotal(declaredTotal: number | undefined, computedSum: number): number {
  return isFiniteNumber(declaredTotal) && declaredTotal > 0 ? declaredTotal : computedSum;
}

function breakdownDelta(
  props: Pick<BreakdownProps, "delta" | "previous" | "format" | "goodWhen">,
  total: number
): ComputedDelta | null {
  const { delta, previous, format = "number", goodWhen = "up" } = props;
  if (isFiniteNumber(delta)) {
    return {
      direction: delta > 0 ? "up" : delta < 0 ? "down" : "flat",
      text: `${Math.abs(delta).toLocaleString("en-US", { maximumFractionDigits: 1 })}%`,
      good: delta === 0 ? null : delta > 0 === (goodWhen === "up"),
    };
  }
  return isFiniteNumber(previous)
    ? computeDeltaFromPrevious(total, previous, format, goodWhen)
    : null;
}

function ringArcsFor(normalized: readonly BreakdownItem[], denom: number): RingArc[] {
  const visible = normalized.filter(i => i.value > 0);
  const gap = visible.length > 1 ? Math.min(0.025, (1 / visible.length) * 0.25) : 0;
  let cursor = 0;
  return visible.map(item => {
    const share = item.value / denom;
    const start = cursor + gap / 2;
    const end = Math.max(start + 0.005, cursor + share - gap / 2);
    cursor += share;
    return {
      ...item,
      path: ringArcPath(start, Math.min(0.999, end), RING_RADIUS, RING_SIZE / 2),
      full: visible.length === 1,
    };
  });
}

function deltaBadgeClass(good: boolean | null): string {
  if (good === true) return "bg-success-tint text-success";
  if (good === false) return "bg-destructive-tint text-destructive";
  return "bg-neutral-tint text-muted-foreground";
}

function DeltaBadge({ delta }: { delta: ComputedDelta }) {
  return (
    <span
      className={cn(
        "inline-flex h-5 items-center gap-1 rounded-xxs px-1.5 text-badge font-medium",
        deltaBadgeClass(delta.good)
      )}
    >
      {delta.direction !== "flat" ? (
        <svg
          aria-hidden="true"
          className="size-2 shrink-0"
          style={delta.direction === "down" ? { transform: "scaleY(-1)" } : undefined}
          viewBox="0 0 8 8"
        >
          <path d="M4 1.2 7.2 6.4H.8L4 1.2Z" fill="currentColor" />
        </svg>
      ) : null}
      <span>{delta.text}</span>
    </span>
  );
}

function SummaryCaption({
  activeItem,
  activeShare,
  label,
}: {
  activeItem: BreakdownItem | null;
  activeShare: number | null;
  label: string;
}) {
  if (!activeItem || activeShare === null) return <span className="truncate">{label}</span>;
  return (
    <>
      <span
        aria-hidden="true"
        className="size-2 shrink-0 rounded-[2px]"
        style={{ background: activeItem.color }}
      />
      <span className="truncate font-medium text-fg">{activeItem.label}</span>
      <span className="shrink-0 text-subtle">· {formatSharePercent(activeShare)}</span>
    </>
  );
}

function RingSegment({
  seg,
  activeKey,
  onActivate,
}: {
  seg: RingArc;
  activeKey: string | null;
  onActivate: (key: string) => void;
}) {
  const isActive = seg.key === activeKey;
  const isDim = activeKey !== null && !isActive;
  const shared = {
    className: "cursor-pointer transition-opacity duration-150",
    onPointerEnter: () => onActivate(seg.key),
    opacity: isDim ? 0.3 : 1,
    stroke: seg.color,
    strokeLinecap: "round" as const,
    strokeWidth: isActive ? 7.5 : 6,
  };
  if (seg.full) {
    return <circle cx={RING_SIZE / 2} cy={RING_SIZE / 2} r={RING_RADIUS} {...shared} />;
  }
  return <path d={seg.path} {...shared} />;
}

function BreakdownRing({
  arcs,
  activeKey,
  activeShare,
  onActivate,
}: {
  arcs: readonly RingArc[];
  activeKey: string | null;
  activeShare: number | null;
  onActivate: (key: string) => void;
}) {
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
        {arcs.map(seg => (
          <RingSegment activeKey={activeKey} key={seg.key} onActivate={onActivate} seg={seg} />
        ))}
      </svg>
      <span className="pointer-events-none absolute text-transcript-caption font-medium text-fg-strong">
        {activeShare !== null ? formatSharePercent(activeShare) : `${arcs.length}`}
      </span>
    </div>
  );
}

function BreakdownBar({
  normalized,
  denom,
  activeKey,
  onActivate,
}: {
  normalized: readonly BreakdownItem[];
  denom: number;
  activeKey: string | null;
  onActivate: (key: string) => void;
}) {
  const lastIndex = normalized.length - 1;
  return (
    <div aria-hidden="true" className="flex h-2 w-full gap-0.5 rounded-full bg-surface-2/60">
      {normalized.map((item, idx) => {
        const share = (item.value / denom) * 100;
        if (share <= 0.05) return null;
        const isActive = item.key === activeKey;
        return (
          <span
            className={cn(
              "h-full min-w-[3px] basis-0 cursor-pointer transition-[opacity,transform] duration-150",
              idx === 0 && "rounded-l-full",
              idx === lastIndex && "rounded-r-full",
              idx > 0 && idx < lastIndex && "rounded-[1.5px]",
              activeKey !== null && !isActive && "opacity-30",
              isActive && "scale-y-125"
            )}
            key={item.key}
            onPointerEnter={() => onActivate(item.key)}
            style={{ flexGrow: share, background: item.color }}
          />
        );
      })}
    </div>
  );
}

function BreakdownRow({
  item,
  share,
  value,
  activeKey,
  onActivate,
}: {
  item: BreakdownItem;
  share: number;
  value: string;
  activeKey: string | null;
  onActivate: (key: string | null) => void;
}) {
  const isActive = item.key === activeKey;
  const isDim = activeKey !== null && !isActive;
  return (
    <li
      className={cn(
        "-mx-2 flex min-h-9 cursor-default items-center gap-2.5 rounded-sm px-2 py-1.5 transition-[background-color,opacity] duration-150",
        isActive && "bg-surface-2/70",
        isDim && "opacity-45"
      )}
      onBlur={() => onActivate(null)}
      onFocus={() => onActivate(item.key)}
      onPointerEnter={() => onActivate(item.key)}
      tabIndex={0}
    >
      <span
        aria-hidden="true"
        className="size-2 shrink-0 rounded-[2px]"
        style={{ background: item.color }}
      />
      <span className="min-w-0 flex-1 truncate text-small-body text-fg">{item.label}</span>
      <span className="shrink-0 text-small-body font-medium text-fg-strong tabular-nums">
        {value}
      </span>
      <span className="w-10 shrink-0 text-right text-meta text-subtle tabular-nums">
        {formatSharePercent(share)}
      </span>
    </li>
  );
}

export function BreakdownNodeView(props: BreakdownProps) {
  const { items, totalLabel = "Total", format = "number", unit, variant = "bar", caption } = props;
  const [activeKey, setActiveKey] = useState<string | null>(null);

  const normalized = useMemo(() => normalizeItems(items), [items]);
  const computedSum = normalized.reduce((sum, item) => sum + item.value, 0);
  const total = resolveTotal(props.total, computedSum);
  const denom = Math.max(total, computedSum, 0.0001);

  const ranked = useMemo(() => [...normalized].sort((a, b) => b.value - a.value), [normalized]);

  const activeItem = normalized.find(i => i.key === activeKey) ?? null;
  const fmt = (n: number) => safeFormat(v => formatMetricValue(v, format, { unit }), n);
  const computedDelta = breakdownDelta(props, total);
  const activeShare = activeItem ? (activeItem.value / denom) * 100 : null;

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
              {fmt(activeItem?.value ?? total)}
            </span>
            {computedDelta && !activeItem ? <DeltaBadge delta={computedDelta} /> : null}
          </div>
          <p className="m-0 mt-0.5 flex items-center gap-1.5 text-meta leading-4 text-muted-foreground">
            <SummaryCaption
              activeItem={activeItem}
              activeShare={activeShare}
              label={caption ?? totalLabel}
            />
          </p>
        </div>

        {variant === "ring" ? (
          <BreakdownRing
            activeKey={activeKey}
            activeShare={activeShare}
            arcs={ringArcsFor(normalized, denom)}
            onActivate={setActiveKey}
          />
        ) : null}
      </div>

      {/* Horizontal stacked bar (when variant="bar") */}
      {variant === "bar" ? (
        <BreakdownBar
          activeKey={activeKey}
          denom={denom}
          normalized={normalized}
          onActivate={setActiveKey}
        />
      ) : null}

      {/* Ranked list under hairline rows */}
      <ul className="m-0 grid list-none divide-y divide-line-soft border-y border-line-soft p-0">
        {ranked.map(item => (
          <BreakdownRow
            activeKey={activeKey}
            item={item}
            key={item.key}
            onActivate={setActiveKey}
            share={(item.value / denom) * 100}
            value={fmt(item.value)}
          />
        ))}
      </ul>
    </div>
  );
}
