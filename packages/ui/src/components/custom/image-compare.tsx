"use client";

import * as m from "@compozy/i18n/messages/ui_controls";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";

import { ArrowRightLeft, RotateCcw, Scaling } from "../../icons";
import { cn } from "../../lib/utils";
import { Button } from "../button";
import { Slider } from "../slider";
import { useImageCompareDrag } from "./hooks/use-image-compare-drag";
import { resolveCompareBoxLayout, type ImageCompareSide } from "./image-compare-model";
import {
  ImageCompareCornerLabel,
  ImageCompareLayer,
  ImageCompareSideMeta,
} from "./image-compare-parts";
import { MEDIA_HATCH_STYLE } from "./media-model";

export type { ImageCompareSide, ImageDimensions } from "./image-compare-model";

export interface ImageCompareProps {
  /** The image on the left of the divider. */
  before: ImageCompareSide;
  /** The image on the right of the divider. */
  after: ImageCompareSide;
  /** Controlled divider position in percent (0 to 100). */
  value?: number;
  defaultValue?: number;
  onValueChange?: (nextPercent: number) => void;
  /** Keyboard step in percent. Defaults to 5. */
  step?: number;
  /** Shows the label, time and caption row above the stage. Defaults to `true`. */
  showHeader?: boolean;
  /** Accessible name of the divider. */
  ariaLabel?: string;
  /**
   * Spoken value of the divider. Defaults to "Showing 40% of the earlier image" for a `before`
   * side labeled "Earlier".
   */
  getValueText?: (percent: number) => string;
  className?: string;
}

const CENTER = 50;

/** A side whose image failed to load at runtime reads as `error`, like a declared failure. */
function withRuntimeFailure(side: ImageCompareSide, failed: ReadonlySet<string>): ImageCompareSide {
  return side.state !== "error" && failed.has(side.src) ? { ...side, state: "error" } : side;
}

/**
 * Two images in one stage with a draggable divider. The divider is a `Slider`, so arrows step,
 * Page keys take large steps, and Home and End go to 0 and 100. Images of different sizes share
 * one box, aligned at the top-left corner, with a size notice. An image that fails to load shows
 * the failure plate of its side.
 */
export function ImageCompare({
  before: beforeInput,
  after: afterInput,
  value,
  defaultValue = CENTER,
  onValueChange,
  step = 5,
  showHeader = true,
  ariaLabel: providedAriaLabel,
  getValueText,
  className,
}: ImageCompareProps) {
  const locale = useLocale();
  const ariaLabel =
    providedAriaLabel === undefined
      ? m.ui_controls_image_comparison_divider({}, { locale })
      : providedAriaLabel;
  // Destructured so the compiler does not treat every field as part of the stage refs.
  const {
    percent,
    dragging,
    measuredBefore,
    measuredAfter,
    stageRef,
    sliderContainerRef,
    commitValue,
    handlePointerDown,
    handlePointerMove,
    handlePointerEnd,
    handleBeforeLoad,
    handleAfterLoad,
  } = useImageCompareDrag({ value, defaultValue, onValueChange });
  const [failedSrcs, setFailedSrcs] = useState<ReadonlySet<string>>(() => new Set());
  const before = withRuntimeFailure(beforeInput, failedSrcs);
  const after = withRuntimeFailure(afterInput, failedSrcs);
  const markFailed = (src: string) =>
    setFailedSrcs(prev => (prev.has(src) ? prev : new Set([...prev, src])));
  const layout = resolveCompareBoxLayout(before, after, measuredBefore, measuredAfter);
  const roundedPct = Math.round(percent);
  const stageMaxHeight = layout.sizesDiffer
    ? "clamp(156px, 25vh, 360px)"
    : "clamp(172px, 29vh, 380px)";
  const valueText = (pct: number) =>
    getValueText
      ? getValueText(pct)
      : m.ui_controls_showing_of_the_image(
          { value: Math.round(pct), label: before.label.toLowerCase() },
          { locale }
        );

  return (
    <div
      className={cn("flex flex-col gap-1.5", className)}
      data-dragging={dragging ? "true" : undefined}
      data-sizes-differ={layout.sizesDiffer ? "true" : undefined}
      data-slot="image-compare"
    >
      {showHeader ? (
        <div className="flex items-start justify-between gap-3">
          <ImageCompareSideMeta
            align="start"
            dimensions={layout.beforeDimensionsLabel}
            showDimensions={layout.sizesDiffer}
            side={before}
          />
          <ImageCompareSideMeta
            align="end"
            dimensions={layout.afterDimensionsLabel}
            showDimensions={layout.sizesDiffer}
            side={after}
          />
        </div>
      ) : null}

      {layout.sizesDiffer ? (
        <div
          className="flex items-center gap-1.5 rounded-sm border border-line bg-surface-2 px-2 py-1 text-micro leading-tight text-muted-foreground"
          data-slot="image-compare-size-notice"
          role="status"
        >
          <Scaling aria-hidden="true" className="size-3 shrink-0 text-subtle" />
          <span className="min-w-0 tabular-nums">
            {m.ui_controls_sizes_differ({}, { locale })}
            {layout.beforeDimensionsLabel} {m.ui_controls_vs({}, { locale })}{" "}
            {layout.afterDimensionsLabel}
            {m.ui_controls_aligned_top_left({}, { locale })}
          </span>
        </div>
      ) : null}

      <div
        className={cn(
          "relative mx-auto touch-none overflow-hidden rounded-md border border-line bg-sunken select-none",
          dragging ? "cursor-ew-resize" : "cursor-col-resize"
        )}
        data-slot="image-compare-stage"
        onDoubleClick={() => commitValue(CENTER)}
        onPointerCancel={handlePointerEnd}
        onPointerDown={handlePointerDown}
        onPointerMove={handlePointerMove}
        onPointerUp={handlePointerEnd}
        ref={stageRef}
        style={{
          aspectRatio: String(layout.aspectRatio),
          width: "100%",
          maxWidth: `calc(${stageMaxHeight} * ${layout.aspectRatio})`,
          ...(layout.sizesDiffer ? MEDIA_HATCH_STYLE : undefined),
        }}
      >
        <ImageCompareLayer
          edge="right"
          heightPct={layout.afterHeightPct}
          onError={() => markFailed(after.src)}
          onLoad={handleAfterLoad}
          side={after}
          sizesDiffer={layout.sizesDiffer}
          visiblePct={100 - percent}
          widthPct={layout.afterWidthPct}
        />
        <div
          className="pointer-events-none absolute inset-0"
          data-slot="image-compare-before"
          style={{ clipPath: `inset(0 ${100 - percent}% 0 0)` }}
        >
          <ImageCompareLayer
            edge="left"
            heightPct={layout.beforeHeightPct}
            onError={() => markFailed(before.src)}
            onLoad={handleBeforeLoad}
            side={before}
            sizesDiffer={layout.sizesDiffer}
            visiblePct={percent}
            widthPct={layout.beforeWidthPct}
          />
        </div>

        <ImageCompareCornerLabel corner="left" label={before.label} />
        <ImageCompareCornerLabel corner="right" label={after.label} />

        <div
          aria-hidden="true"
          className="pointer-events-none absolute inset-y-0 z-10 w-px -translate-x-1/2 bg-fg-strong shadow-card"
          data-slot="image-compare-divider"
          style={{ left: `${percent}%` }}
        >
          <span className="absolute top-1/2 left-1/2 flex h-7 w-5 -translate-x-1/2 -translate-y-1/2 items-center justify-center rounded-pill border border-line-strong bg-popover text-fg-strong shadow-pop">
            <ArrowRightLeft className="size-3" />
          </span>
        </div>
      </div>

      <div className="flex items-center gap-2.5 pt-0.5" ref={sliderContainerRef}>
        <Slider
          aria-label={ariaLabel}
          className="min-w-0 flex-1"
          getAriaValueText={(_formatted, numeric) => valueText(numeric)}
          largeStep={10}
          max={100}
          min={0}
          onValueChange={next => {
            const numeric = Array.isArray(next) ? next[0] : next;
            if (typeof numeric === "number") commitValue(numeric);
          }}
          step={step}
          tone="neutral"
          value={percent}
        />
        {/* The slot stays at the center too, so the track keeps its length during a drag. */}
        <span className="flex size-button-icon-xs shrink-0">
          {roundedPct !== CENTER ? (
            <Button
              aria-label={m.ui_controls_center_comparison_divider({}, { locale })}
              onClick={() => commitValue(CENTER)}
              size="icon-xs"
              type="button"
              variant="quiet"
            >
              <RotateCcw aria-hidden="true" />
            </Button>
          ) : null}
        </span>
        <span className="w-8 shrink-0 text-right text-micro text-muted-foreground tabular-nums">
          {roundedPct}%
        </span>
      </div>
    </div>
  );
}
