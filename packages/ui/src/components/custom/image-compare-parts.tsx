"use client";

import * as m from "@compozy/i18n/messages/ui_controls";
import { useLocale } from "@compozy/i18n/react";
import type { SyntheticEvent } from "react";

import { AlertCircle } from "../../icons";
import { cn } from "../../lib/utils";
import { Tooltip, TooltipContent, TooltipTrigger } from "../tooltip";
import type { ImageCompareSide } from "./image-compare-model";
import { MEDIA_HATCH_STYLE, formatMediaClockTime } from "./media-model";
import { Time } from "./time";

/** Label, capture clock and caption (or the size when sizes differ) above one side. */
export function ImageCompareSideMeta({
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
  const locale = useLocale();
  const secondary = showDimensions && dimensions ? dimensions : side.caption;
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
                <button
                  className="min-w-0 cursor-default truncate rounded-xxs text-subtle tabular-nums outline-none focus-visible:shadow-focus-ring"
                  type="button"
                />
              }
            >
              <time data-slot="time" dateTime={side.timestamp}>
                {formatMediaClockTime(side.timestamp, locale)}
              </time>
            </TooltipTrigger>
            <TooltipContent>
              <Time iso={side.timestamp} mode="absolute" />
            </TooltipContent>
          </Tooltip>
        ) : null}
      </div>
      {secondary ? (
        <span
          className="max-w-full truncate text-micro text-muted-foreground tabular-nums"
          title={side.caption}
        >
          {secondary}
        </span>
      ) : null}
    </div>
  );
}

/**
 * One stage layer: the image at its fitted size, or a hatched plate when it failed to load.
 * Both layers share the top-left origin so different sizes align at the corner. The divider leaves
 * `visiblePct` of a layer in view, from its `edge`: the failure text stays inside that part.
 */
export function ImageCompareLayer({
  side,
  edge,
  visiblePct,
  sizesDiffer,
  widthPct,
  heightPct,
  onLoad,
  onError,
}: {
  side: ImageCompareSide;
  edge: "left" | "right";
  visiblePct: number;
  sizesDiffer: boolean;
  widthPct: number;
  heightPct: number;
  onLoad: (event: SyntheticEvent<HTMLImageElement>) => void;
  onError?: () => void;
}) {
  const locale = useLocale();
  if (side.state === "error") {
    return (
      <div
        className="absolute inset-0 bg-sunken text-muted-foreground"
        data-slot="image-compare-failed"
        style={MEDIA_HATCH_STYLE}
      >
        <div
          className={cn(
            "absolute inset-y-0 flex flex-col items-center justify-center gap-1 overflow-hidden px-4",
            edge === "left" ? "left-0" : "right-0"
          )}
          style={{ width: `${visiblePct}%` }}
        >
          <AlertCircle aria-hidden="true" className="size-4 shrink-0 text-destructive" />
          <span className="text-center text-micro font-medium text-balance">
            {m.ui_controls_image_unavailable({ label: side.label }, { locale })}
          </span>
        </div>
      </div>
    );
  }
  return (
    <img
      alt={side.alt}
      className={cn(
        "pointer-events-none absolute top-0 left-0 block",
        sizesDiffer ? "object-contain object-left-top" : "size-full object-contain"
      )}
      decoding="async"
      draggable={false}
      onError={onError}
      onLoad={onLoad}
      src={side.src}
      style={sizesDiffer ? { width: `${widthPct}%`, height: `${heightPct}%` } : undefined}
    />
  );
}

/** Opaque corner plate naming one side, readable on any image. */
export function ImageCompareCornerLabel({
  label,
  corner,
}: {
  label: string;
  corner: "left" | "right";
}) {
  return (
    <span
      aria-hidden="true"
      className={cn(
        "pointer-events-none absolute top-2 rounded-xxs border border-line bg-popover px-1.5 py-0.5 text-micro leading-none font-medium text-fg-strong shadow-card",
        corner === "left" ? "left-2" : "right-2"
      )}
    >
      {label}
    </span>
  );
}
