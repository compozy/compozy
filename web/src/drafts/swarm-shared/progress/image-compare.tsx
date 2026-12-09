/**
 * Generic `ImageCompare` primitive (`_uiux.md` §Component plan).
 * Overlays two images with a pointer-draggable divider backed by `@compozy/ui` `<Slider>`
 * for full keyboard control (arrows, Home, End, PageUp, PageDown). When sizes differ,
 * fits both inside the same box aligned at the top-left corner and displays a calm notice.
 * Contains zero domain-specific wording so it can graduate directly into `@compozy/ui`.
 */
import { AlertCircle, ArrowRightLeft, Scaling } from "@compozy/ui/icons";

import { Button, Slider, Time, Tooltip, TooltipContent, TooltipTrigger, cn } from "@compozy/ui";

import { useImageCompareDrag } from "./hooks/use-image-compare-drag";
import {
  resolveCompareBoxLayout,
  type ImageCompareSide,
} from "./image-compare-model";
import { MEDIA_HATCH_STYLE, formatMediaClockTime } from "./media-strip-model";

export type { ImageCompareSide, ImageDimensions } from "./image-compare-model";

export interface ImageCompareProps {
  before: ImageCompareSide;
  after: ImageCompareSide;
  /** Controlled divider position in percent (0 to 100). */
  value?: number;
  defaultValue?: number;
  onValueChange?: (nextPercent: number) => void;
  /** Keyboard step in percent (defaults to 5). */
  step?: number;
  /** Show the built-in before/after metadata header row. Defaults to `true`. */
  showHeader?: boolean;
  ariaLabel?: string;
  className?: string;
}

function CompareSideMeta({
  side,
  align,
  dimensions,
  showDimensions,
}: {
  side: ImageCompareSide;
  align: "start" | "end";
  dimensions: string | null;
  showDimensions: boolean;
}) {
  return (
    <div
      className={cn(
        "flex min-w-0 flex-1 flex-col gap-0.5",
        align === "end" ? "items-end text-right" : "items-start text-left"
      )}
    >
      <div className="flex max-w-full items-center gap-1.5 text-micro">
        <span className="shrink-0 font-medium text-fg-strong">{side.label}</span>
        {side.timestamp ? (
          <Tooltip>
            <TooltipTrigger
              render={
                <time
                  className="cursor-default truncate rounded-xxs text-subtle tabular-nums outline-none focus-visible:shadow-focus-ring"
                  data-slot="time"
                  dateTime={side.timestamp}
                  tabIndex={0}
                />
              }
            >
              {formatMediaClockTime(side.timestamp)}
            </TooltipTrigger>
            <TooltipContent>
              <Time iso={side.timestamp} mode="absolute" />
            </TooltipContent>
          </Tooltip>
        ) : null}
      </div>
      {side.caption || (showDimensions && dimensions) ? (
        <span
          className="max-w-full truncate text-micro text-muted-foreground tabular-nums"
          title={side.caption}
        >
          {showDimensions && dimensions ? dimensions : side.caption}
        </span>
      ) : null}
    </div>
  );
}

export function ImageCompare({
  before,
  after,
  value,
  defaultValue = 50,
  onValueChange,
  step = 5,
  showHeader = true,
  ariaLabel = "Image comparison divider",
  className,
}: ImageCompareProps) {
  const {
    percent,
    dragging,
    stageRef,
    sliderContainerRef,
    measuredBefore,
    measuredAfter,
    commitValue,
    handlePointerDown,
    handlePointerMove,
    handlePointerEnd,
    handleBeforeLoad,
    handleAfterLoad,
  } = useImageCompareDrag({ value, defaultValue, onValueChange });

  const layout = resolveCompareBoxLayout(before, after, measuredBefore, measuredAfter);
  const roundedPct = Math.round(percent);
  const stageMaxH = layout.sizesDiffer
    ? "clamp(156px, 25vh, 360px)"
    : "clamp(172px, 29vh, 380px)";

  return (
    <div
      className={cn("flex flex-col gap-1.5", className)}
      data-dragging={dragging ? "true" : undefined}
      data-sizes-differ={layout.sizesDiffer ? "true" : undefined}
      data-slot="image-compare"
    >
      {showHeader ? (
        <div className="flex items-start justify-between gap-3">
          <CompareSideMeta
            align="start"
            dimensions={layout.beforeDimensionsLabel}
            showDimensions={layout.sizesDiffer}
            side={before}
          />
          <CompareSideMeta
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
          data-testid="image-compare-size-notice"
          role="status"
        >
          <Scaling aria-hidden="true" className="size-3 shrink-0 text-subtle" />
          <span className="min-w-0 tabular-nums">
            Sizes differ ({layout.beforeDimensionsLabel} vs {layout.afterDimensionsLabel}) ·
            aligned top left
          </span>
        </div>
      ) : null}

      <div
        className={cn(
          "relative mx-auto touch-none overflow-hidden rounded-md border border-line bg-sunken select-none",
          dragging ? "cursor-ew-resize" : "cursor-col-resize"
        )}
        data-testid="image-compare-stage"
        onDoubleClick={() => commitValue(50)}
        onPointerCancel={handlePointerEnd}
        onPointerDown={handlePointerDown}
        onPointerMove={handlePointerMove}
        onPointerUp={handlePointerEnd}
        ref={stageRef}
        style={{
          aspectRatio: String(layout.aspectRatio),
          width: "100%",
          maxWidth: `calc(${stageMaxH} * ${layout.aspectRatio})`,
          ...(layout.sizesDiffer ? MEDIA_HATCH_STYLE : undefined),
        }}
      >
        {/* Base layer: After (visible on the right of the divider) */}
        {after.state === "error" ? (
          <div
            className="pointer-events-none absolute inset-0 flex flex-col items-center justify-center gap-1 bg-sunken text-muted-foreground"
            style={MEDIA_HATCH_STYLE}
          >
            <AlertCircle aria-hidden="true" className="size-4 text-destructive" />
            <span className="text-micro font-medium">After image failed to load</span>
          </div>
        ) : (
          <img
            alt={after.alt}
            className={cn(
              "pointer-events-none absolute top-0 left-0 block",
              layout.sizesDiffer ? "object-contain object-left-top" : "size-full object-contain"
            )}
            decoding="async"
            draggable={false}
            onLoad={handleAfterLoad}
            src={after.src}
            style={
              layout.sizesDiffer
                ? { width: `${layout.afterWidthPct}%`, height: `${layout.afterHeightPct}%` }
                : undefined
            }
          />
        )}

        {/* Overlay layer: Before (clipped to [0..percent%] on the left of the divider) */}
        <div
          className="pointer-events-none absolute inset-0"
          style={{ clipPath: `inset(0 ${100 - percent}% 0 0)` }}
        >
          {before.state === "error" ? (
            <div
              className="flex size-full flex-col items-center justify-center gap-1 bg-sunken text-muted-foreground"
              style={MEDIA_HATCH_STYLE}
            >
              <AlertCircle aria-hidden="true" className="size-4 text-destructive" />
              <span className="text-micro font-medium">Before image failed to load</span>
            </div>
          ) : (
            <img
              alt={before.alt}
              className={cn(
                "pointer-events-none absolute top-0 left-0 block",
                layout.sizesDiffer ? "object-contain object-left-top" : "size-full object-contain"
              )}
              decoding="async"
              draggable={false}
              onLoad={handleBeforeLoad}
              src={before.src}
              style={
                layout.sizesDiffer
                  ? { width: `${layout.beforeWidthPct}%`, height: `${layout.beforeHeightPct}%` }
                  : undefined
              }
            />
          )}
        </div>

        {/* Corner side plates: opaque popover surface so they read on any screenshot */}
        <span
          aria-hidden="true"
          className="pointer-events-none absolute top-2 left-2 rounded-xxs border border-line bg-popover px-1.5 py-0.5 text-micro leading-none font-medium text-fg-strong shadow-card"
        >
          {before.label}
        </span>
        <span
          aria-hidden="true"
          className="pointer-events-none absolute top-2 right-2 rounded-xxs border border-line bg-popover px-1.5 py-0.5 text-micro leading-none font-medium text-fg-strong shadow-card"
        >
          {after.label}
        </span>

        {/* Draggable divider line + grip handle */}
        <div
          aria-hidden="true"
          className="pointer-events-none absolute inset-y-0 z-10 w-px -translate-x-1/2 bg-fg-strong shadow-card"
          data-testid="image-compare-divider"
          style={{ left: `${percent}%` }}
        >
          <span className="absolute top-1/2 left-1/2 flex h-7 w-5 -translate-x-1/2 -translate-y-1/2 items-center justify-center rounded-pill border border-line-strong bg-popover text-fg-strong shadow-pop">
            <ArrowRightLeft className="size-3" />
          </span>
        </div>
      </div>

      {/* Keyboard-operable Slider control synchronized with the visual divider */}
      <div className="flex items-center gap-2.5 pt-0.5" ref={sliderContainerRef}>
        <Slider
          aria-label={ariaLabel}
          className="min-w-0 flex-1"
          data-testid="image-compare-slider"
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
        <span className="w-8 shrink-0 text-right text-micro text-muted-foreground tabular-nums">
          {roundedPct}%
        </span>
        {roundedPct !== 50 ? (
          <Button
            aria-label="Center comparison divider"
            onClick={() => commitValue(50)}
            size="xs"
            type="button"
            variant="quiet"
          >
            50%
          </Button>
        ) : null}
      </div>
    </div>
  );
}
