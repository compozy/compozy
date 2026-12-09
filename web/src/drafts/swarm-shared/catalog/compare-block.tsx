/**
 * `compare` block renderer (`_dx.md` §Block catalog (v1), US-024 AC-2 & EC-3).
 * Overlays `before` and `after` images in one frame with a pointer-draggable divider and
 * synced keyboard-operable `@compozy/ui` `Slider` (ArrowLeft/Right, Home, End).
 * Shows a calm inline notice whenever before and after dimensions differ.
 */
import { AlertCircle, GripVertical, Info } from "@compozy/ui/icons";

import { Skeleton, Slider } from "@compozy/ui";

import type { CatalogCompareAsset } from "./catalog-types";
import { useCompareDivider } from "./hooks/use-compare-divider";

export interface CompareBlockProps {
  before: CatalogCompareAsset;
  after: CatalogCompareAsset;
  initialPosition?: number;
  loading?: boolean;
  error?: string;
}

export function CompareBlock({
  before,
  after,
  initialPosition = 50,
  loading = false,
  error,
}: CompareBlockProps) {
  const divider = useCompareDivider(initialPosition);

  if (loading) {
    return (
      <div aria-busy="true" className="flex flex-col gap-2" data-slot="catalog-compare-block">
        <Skeleton className="h-28 w-full rounded-lg" />
        <Skeleton className="h-4 w-48" />
      </div>
    );
  }

  if (error) {
    return (
      <div
        className="flex items-center gap-2 border-b border-line py-2 text-meta text-destructive"
        data-slot="catalog-compare-block"
        role="alert"
      >
        <AlertCircle aria-hidden="true" className="size-4 shrink-0" />
        <span>{error}</span>
      </div>
    );
  }

  const sizeMismatch =
    before.width !== undefined &&
    before.height !== undefined &&
    after.width !== undefined &&
    after.height !== undefined &&
    (before.width !== after.width || before.height !== after.height);

  const stageW = after.width ?? before.width ?? 960;
  const stageH = after.height ?? before.height ?? 320;
  const stageMaxH = sizeMismatch ? 104 : 114;
  const maxStageWidthPx = Math.round((stageMaxH * stageW) / Math.max(1, stageH));

  return (
    <div className="flex min-w-0 flex-col gap-1" data-slot="catalog-compare-block">
      <div
        className="relative mx-auto cursor-ew-resize overflow-hidden rounded-lg border border-line bg-sunken select-none"
        onPointerDown={divider.handlePointerDown}
        onPointerMove={divider.handlePointerMove}
        onPointerUp={divider.handlePointerUp}
        ref={divider.frameRef}
        style={{
          aspectRatio: `${stageW} / ${stageH}`,
          width: `min(100%, ${maxStageWidthPx}px)`,
        }}
      >
        {/* After layer (full base) */}
        <img
          alt={`After: ${after.caption}`}
          className="pointer-events-none absolute inset-0 h-full w-full object-cover"
          draggable={false}
          src={after.asset}
        />

        {/* Before layer clipped to divider percentage */}
        <div
          className="pointer-events-none absolute inset-0"
          style={{ clipPath: `inset(0 ${100 - divider.position}% 0 0)` }}
        >
          <img
            alt={`Before: ${before.caption}`}
            className="h-full w-full object-cover"
            draggable={false}
            src={before.asset}
          />
        </div>

        {/* Corner labels directly on the image */}
        <span className="pointer-events-none absolute top-1.5 left-1.5 rounded-sm border border-line bg-canvas/90 px-1.5 py-0.5 text-micro font-medium text-fg">
          Before
        </span>
        <span className="pointer-events-none absolute top-1.5 right-1.5 rounded-sm border border-line bg-canvas/90 px-1.5 py-0.5 text-micro font-medium text-fg">
          After
        </span>

        {/* Divider line + handle */}
        <div
          aria-hidden="true"
          className="pointer-events-none absolute inset-y-0 z-10 w-px bg-fg-strong"
          style={{ left: `${divider.position}%` }}
        >
          <span className="absolute top-1/2 left-1/2 flex size-5 -translate-x-1/2 -translate-y-1/2 items-center justify-center rounded-pill border border-line-strong bg-canvas text-fg shadow-card">
            <GripVertical className="size-3" />
          </span>
        </div>
      </div>

      {/* Keyboard-accessible Slider synced with the divider */}
      <div className="flex items-center gap-3">
        <span className="shrink-0 text-micro text-subtle">Before</span>
        <Slider
          aria-label="Compare before and after"
          max={100}
          min={0}
          onValueChange={val => {
            const next = Array.isArray(val) ? (val[0] ?? 50) : val;
            divider.setPosition(next);
          }}
          value={divider.position}
        />
        <span className="shrink-0 text-micro text-subtle tabular-nums">{divider.position}%</span>
      </div>

      {/* Captions */}
      <div className="grid grid-cols-2 gap-3 text-micro text-muted-foreground">
        <span className="truncate" title={before.caption}>
          <span className="font-medium text-fg">Before: </span>
          {before.caption}
        </span>
        <span className="truncate text-right" title={after.caption}>
          <span className="font-medium text-fg">After: </span>
          {after.caption}
        </span>
      </div>

      {sizeMismatch ? (
        <div
          className="flex items-start gap-1.5 text-micro leading-snug text-muted-foreground"
          role="note"
        >
          <Info aria-hidden="true" className="mt-0.5 size-3.5 shrink-0 text-subtle" />
          <span>
            Sizes differ: Before is {before.width} × {before.height} and After is {after.width} ×{" "}
            {after.height}. Fitted to the same frame.
          </span>
        </div>
      ) : null}
    </div>
  );
}
