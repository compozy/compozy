/**
 * `progress` block renderer (`_dx.md` §Block catalog (v1)).
 * Combines AffectUI `agent-time-split-clean.tsx` tick-strip craft (largest-remainder tick
 * distribution, hover/focus segment isolation) with `@compozy/ui` token discipline.
 * Neutral by default; color marks only `attn` and `destructive` segments.
 */
import { AlertCircle, RotateCcw } from "@compozy/ui/icons";
import { useState } from "react";

import { Button, Skeleton, StackedProgress, cn } from "@compozy/ui";

import { NumberTicker } from "../number-ticker";
import type { CatalogProgressSegment, CatalogTone } from "./catalog-types";

export interface ProgressBlockProps {
  segments: readonly CatalogProgressSegment[];
  total: number;
  label: string;
  caption?: string;
  ticks?: number;
  loading?: boolean;
  error?: string;
}

function distributeTicks(values: readonly number[], total: number, count: number): number[] {
  if (total <= 0) return values.map(() => 0);
  const raw = values.map(v => (v / total) * count);
  const out = raw.map((r, idx) => ((values[idx] ?? 0) > 0 ? Math.max(1, Math.floor(r)) : 0));
  let remaining = count - out.reduce((a, b) => a + b, 0);
  const order = raw
    .map((r, idx) => ({ rem: r - Math.floor(r), idx }))
    .sort((a, b) => b.rem - a.rem);

  for (let k = 0; remaining > 0 && k < order.length * 2; k += 1) {
    const idx = order[k % order.length]?.idx ?? 0;
    if ((values[idx] ?? 0) > 0) {
      out[idx] = (out[idx] ?? 0) + 1;
      remaining -= 1;
    }
  }
  while (remaining < 0) {
    const largest = out.indexOf(Math.max(...out));
    if (largest < 0) break;
    out[largest] = Math.max(0, (out[largest] ?? 0) - 1);
    remaining += 1;
  }
  return out;
}

function segmentTickClass(tone: CatalogTone, index: number): string {
  if (tone === "attn") return "bg-attn";
  if (tone === "destructive") return "bg-destructive";
  return index === 0 ? "bg-fg" : "bg-viz-bar";
}

function toStackedTone(tone: CatalogTone): "neutral" | "attn" | "destructive" {
  if (tone === "attn") return "attn";
  if (tone === "destructive") return "destructive";
  return "neutral";
}

export function ProgressBlock({
  segments,
  total,
  label,
  caption,
  ticks = 48,
  loading = false,
  error,
}: ProgressBlockProps) {
  const [focusedIndex, setFocusedIndex] = useState<number | null>(null);
  const [recovered, setRecovered] = useState(false);

  if (loading) {
    return (
      <div
        aria-busy="true"
        className="flex flex-col gap-2.5 py-1"
        data-slot="catalog-progress-block"
      >
        <div className="flex items-center justify-between gap-2">
          <Skeleton className="h-4 w-36" />
          <Skeleton className="h-3.5 w-16" />
        </div>
        <Skeleton className="h-5 w-full rounded-sm" />
        <div className="flex gap-4">
          <Skeleton className="h-3.5 w-20" />
          <Skeleton className="h-3.5 w-20" />
        </div>
      </div>
    );
  }

  if (error && !recovered) {
    return (
      <div
        className="flex items-center justify-between gap-2 rounded-md border border-line bg-destructive-tint px-3 py-2 text-meta text-destructive"
        data-slot="catalog-progress-block"
        role="alert"
      >
        <span className="flex min-w-0 items-center gap-2">
          <AlertCircle aria-hidden="true" className="size-3.5 shrink-0" />
          <span className="min-w-0 flex-1">{error}</span>
        </span>
        <Button onClick={() => setRecovered(true)} size="xs" type="button" variant="secondary">
          <RotateCcw aria-hidden="true" className="size-3" />
          Retry
        </Button>
      </div>
    );
  }

  const values = segments.map(seg => Math.max(0, seg.value));
  const sum = values.reduce((a, b) => a + b, 0);
  const effectiveTotal = Math.max(total, sum);
  const tickCounts = distributeTicks(values, effectiveTotal, ticks);
  const tickOwners: { key: string; segIndex: number }[] = [];

  tickCounts.forEach((count, segIndex) => {
    const seg = segments[segIndex];
    for (let k = 0; k < count; k += 1) {
      tickOwners.push({ key: `${seg?.id ?? segIndex}-t${k}`, segIndex });
    }
  });
  while (tickOwners.length < ticks) {
    tickOwners.push({ key: `empty-t${tickOwners.length}`, segIndex: -1 });
  }

  return (
    <div className="flex min-w-0 flex-col gap-2.5" data-slot="catalog-progress-block">
      <div className="flex min-w-0 items-baseline justify-between gap-2">
        <span className="truncate text-small-body font-medium text-fg-strong">{label}</span>
        {caption ? (
          <span className="shrink-0 text-micro text-subtle tabular-nums">{caption}</span>
        ) : (
          <span className="shrink-0 text-micro text-subtle tabular-nums">
            <NumberTicker value={sum} /> / {effectiveTotal}
          </span>
        )}
      </div>

      {/* Tick strip ported from AffectUI agent-time-split-clean with CompozyOS tokens */}
      <div
        aria-hidden="true"
        className="grid h-5 gap-0.5"
        style={{ gridTemplateColumns: `repeat(${ticks}, minmax(0, 1fr))` }}
      >
        {tickOwners.map(tick => {
          const seg = tick.segIndex >= 0 ? segments[tick.segIndex] : null;
          const dimmed = focusedIndex !== null && focusedIndex !== tick.segIndex;
          return (
            <span
              className={cn(
                "rounded-[1.5px] transition-opacity duration-fast ease-out motion-reduce:transition-none",
                seg ? segmentTickClass(seg.tone, tick.segIndex) : "bg-surface-2",
                dimmed && "opacity-20"
              )}
              key={tick.key}
            />
          );
        })}
      </div>

      {/* Screen-reader semantic StackedProgress summary */}
      <StackedProgress
        ariaLabel={`${label}: ${segments.map(s => `${s.label} ${s.value}`).join(", ")}`}
        className="sr-only"
        segments={segments.map(s => ({
          value: s.value,
          tone: toStackedTone(s.tone),
          label: s.label,
        }))}
        total={effectiveTotal}
      />

      <ul className="m-0 flex list-none flex-wrap items-center gap-x-4 gap-y-1.5 p-0">
        {segments.map((seg, idx) => {
          const pct = effectiveTotal > 0 ? Math.round((seg.value / effectiveTotal) * 100) : 0;
          const active = focusedIndex === idx;
          const dimmed = focusedIndex !== null && !active;
          return (
            <li key={seg.id}>
              <button
                aria-pressed={active}
                className={cn(
                  "flex items-center gap-1.5 rounded-xs px-1 py-0.5 text-left text-micro outline-none transition-opacity duration-fast ease-out focus-visible:shadow-focus-ring",
                  dimmed ? "opacity-40" : "opacity-100"
                )}
                onBlur={() => setFocusedIndex(null)}
                onClick={() => setFocusedIndex(active ? null : idx)}
                onFocus={() => setFocusedIndex(idx)}
                onMouseEnter={() => setFocusedIndex(idx)}
                onMouseLeave={() => setFocusedIndex(null)}
                type="button"
              >
                <span
                  aria-hidden="true"
                  className={cn("h-2.5 w-1 shrink-0 rounded-pill", segmentTickClass(seg.tone, idx))}
                />
                <span className="font-medium text-fg tabular-nums">
                  <NumberTicker value={seg.value} />
                </span>
                <span className="text-muted-foreground">{seg.label}</span>
                <span className="text-subtle tabular-nums">{pct}%</span>
              </button>
            </li>
          );
        })}
      </ul>
    </div>
  );
}
