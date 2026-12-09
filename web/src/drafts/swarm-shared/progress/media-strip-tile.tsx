/**
 * Single tile inside the generic `MediaStrip` filmstrip.
 * Combines Worqio `MediaFrame` hatched lifecycle states (loading, unavailable, error + Retry)
 * with AffectUI `agent-checkpoints-clean.tsx` timeline rail dot anatomy, built on Compozy tokens.
 * Optional side tags (`"Before"` / `"After"`) render below the checkpoint rail so the
 * compact thumbnail itself stays completely unobstructed.
 */
import { AlertCircle, CircleOff, ImageIcon, RefreshCw } from "@compozy/ui/icons";

import { Time, Tooltip, TooltipContent, TooltipTrigger, cn } from "@compozy/ui";

import {
  MEDIA_HATCH_STYLE,
  formatMediaClockTime,
  resolveMediaStripTileState,
  type MediaStripItem,
} from "./media-strip-model";

export type MediaStripTileScale = "regular" | "featured" | "solo";
export type MediaStripTileSelection = "none" | "selected" | "paired";

export interface MediaStripTileProps {
  item: MediaStripItem;
  index: number;
  total: number;
  selection: MediaStripTileSelection;
  scale: MediaStripTileScale;
  runtimeFailed: boolean;
  hideTimeLabel?: boolean;
  tileRef: (el: HTMLButtonElement | null) => void;
  onSelect: () => void;
  onActivate: () => void;
  onImageError: () => void;
  onRetry?: () => void;
  onHoverChange?: (hovering: boolean) => void;
}

function TileCanvas({
  item,
  effectiveState,
  featured,
  onImageError,
}: {
  item: MediaStripItem;
  effectiveState: ReturnType<typeof resolveMediaStripTileState>;
  featured: boolean;
  onImageError: () => void;
}) {
  if (effectiveState === "loading") {
    return (
      <span
        aria-busy="true"
        className="flex size-full flex-col items-center justify-center gap-1 text-subtle"
        style={MEDIA_HATCH_STYLE}
      >
        <ImageIcon
          aria-hidden="true"
          className="size-4 motion-safe:animate-pulse motion-reduce:animate-none"
        />
        <span className="sr-only">Loading image</span>
      </span>
    );
  }

  if (effectiveState === "error") {
    return (
      <span
        className={cn(
          "flex size-full items-center justify-center gap-1 px-1 text-center text-muted-foreground",
          featured ? "flex-col pb-5" : "items-start pt-1"
        )}
        style={MEDIA_HATCH_STYLE}
      >
        <AlertCircle aria-hidden="true" className="size-3 shrink-0 text-destructive" />
        {featured ? (
          <span className="text-micro leading-none font-medium text-fg">Failed to load</span>
        ) : (
          <span className="sr-only">Failed to load</span>
        )}
      </span>
    );
  }

  if (effectiveState === "unavailable" || !item.src) {
    return (
      <span
        className="flex size-full flex-col items-center justify-center gap-1 px-1.5 text-center text-subtle"
        style={MEDIA_HATCH_STYLE}
      >
        <CircleOff aria-hidden="true" className="size-3.5 shrink-0" />
        <span className="text-micro leading-tight">Unavailable</span>
      </span>
    );
  }

  return (
    <img
      alt={item.alt}
      className="block size-full object-cover object-top"
      decoding="async"
      height={item.height}
      loading="lazy"
      onError={onImageError}
      src={item.src}
      width={item.width}
    />
  );
}

export function MediaStripTile({
  item,
  index,
  total,
  selection,
  scale,
  runtimeFailed,
  hideTimeLabel = false,
  tileRef,
  onSelect,
  onActivate,
  onImageError,
  onRetry,
  onHoverChange,
}: MediaStripTileProps) {
  const effectiveState = resolveMediaStripTileState(item, runtimeFailed);
  const selected = selection === "selected";
  const paired = selection === "paired";
  const featured = scale === "featured" || scale === "solo";
  const isFirst = index === 0;
  const isLast = index === total - 1;
  const widthClass = scale === "solo" ? "w-44" : scale === "featured" ? "w-32" : "w-17";

  return (
    <div
      className={cn("group/tile relative flex shrink-0 flex-col items-stretch", widthClass)}
      data-featured={featured ? "true" : undefined}
      data-selected={selected ? "true" : undefined}
      data-slot="media-strip-item"
      data-state={effectiveState}
    >
      <div className="relative">
        <button
          aria-current={selected ? "true" : undefined}
          aria-label={`${item.tag ? `${item.tag}, ` : ""}${item.caption ?? item.alt}, ${index + 1} of ${total}${
            effectiveState === "error"
              ? ", failed to load"
              : effectiveState === "loading"
                ? ", loading"
                : effectiveState === "unavailable"
                  ? ", unavailable"
                  : ""
          }`}
          className={cn(
            "relative block aspect-[16/10] w-full overflow-hidden rounded-sm border bg-sunken text-left outline-none",
            "transition-[border-color,opacity,box-shadow] duration-fast ease-out",
            "focus-visible:shadow-focus-ring",
            selected
              ? "border-line-strong ring-1 ring-line-strong"
              : paired
                ? "border-line-strong opacity-95"
                : "border-line opacity-85 hover:border-line-strong hover:opacity-100"
          )}
          data-testid={`media-strip-tile-${item.id}`}
          onBlur={() => onHoverChange?.(false)}
          onClick={onSelect}
          onDoubleClick={effectiveState === "ready" ? onActivate : undefined}
          onFocus={() => onHoverChange?.(true)}
          onMouseEnter={() => onHoverChange?.(true)}
          onMouseLeave={() => onHoverChange?.(false)}
          ref={tileRef}
          tabIndex={selected ? 0 : -1}
          type="button"
        >
          <TileCanvas
            effectiveState={effectiveState}
            featured={featured}
            item={item}
            onImageError={onImageError}
          />
        </button>

        {effectiveState === "error" && onRetry ? (
          <button
            aria-label={`Retry loading ${item.caption ?? item.alt}`}
            className="absolute bottom-1 left-1/2 inline-flex h-4.5 -translate-x-1/2 items-center gap-0.5 rounded-xxs border border-line bg-popover px-1.5 text-micro leading-none font-medium text-fg shadow-card outline-none transition-colors duration-fast ease-out hover:bg-surface-2 hover:text-fg-strong focus-visible:shadow-focus-ring"
            data-slot="media-strip-retry"
            data-testid={`media-strip-retry-${item.id}`}
            onClick={onRetry}
            type="button"
          >
            <RefreshCw aria-hidden="true" className="size-2.5" />
            <span>Retry</span>
          </button>
        ) : null}
      </div>

      {/* Horizontal checkpoint rail connecting thumbnails left-to-right */}
      <div aria-hidden="true" className="relative mt-1 flex h-2 items-center">
        {!isFirst ? (
          <span className="absolute top-1/2 right-1/2 -left-1 h-px -translate-y-1/2 bg-line" />
        ) : null}
        {!isLast ? (
          <span className="absolute top-1/2 -right-1 left-1/2 h-px -translate-y-1/2 bg-line" />
        ) : null}
        <span
          className={cn(
            "relative z-10 mx-auto rounded-pill border transition-colors duration-fast ease-out",
            selected || paired
              ? "size-2 border-canvas bg-fg-strong"
              : featured
                ? "size-1.5 border-line-strong bg-fg-2"
                : "size-1.5 border-line-strong bg-canvas"
          )}
        />
      </div>

      {/* Side tag ("Before"/"After") or time-only label; fades cleanly when horizontally clipped */}
      <div
        className={cn(
          "mt-0.5 flex h-4 items-center justify-center gap-1 px-0.5 transition-opacity duration-fast ease-out",
          hideTimeLabel && "pointer-events-none opacity-0"
        )}
      >
        {item.tag ? (
          <Tooltip>
            <TooltipTrigger
              render={
                <span
                  className="cursor-default truncate rounded-xxs text-micro leading-none font-medium text-fg-strong outline-none focus-visible:shadow-focus-ring"
                  data-slot="media-strip-tag"
                  tabIndex={selected ? 0 : -1}
                />
              }
            >
              {item.tag}
            </TooltipTrigger>
            <TooltipContent>
              {item.timestamp ? (
                <span className="flex items-center gap-1.5">
                  <span>{item.tag}</span>
                  <span aria-hidden="true">·</span>
                  <Time iso={item.timestamp} mode="absolute" />
                </span>
              ) : (
                item.tag
              )}
            </TooltipContent>
          </Tooltip>
        ) : item.timestamp ? (
          <Tooltip>
            <TooltipTrigger
              render={
                <time
                  className={cn(
                    "cursor-default truncate rounded-xxs text-micro leading-none tabular-nums outline-none focus-visible:shadow-focus-ring",
                    selected ? "font-medium text-fg" : "text-subtle"
                  )}
                  data-slot="time"
                  dateTime={item.timestamp}
                  tabIndex={selected ? 0 : -1}
                />
              }
            >
              {formatMediaClockTime(item.timestamp)}
            </TooltipTrigger>
            <TooltipContent>
              <Time iso={item.timestamp} mode="absolute" />
            </TooltipContent>
          </Tooltip>
        ) : (
          <span className="truncate text-micro leading-none text-subtle tabular-nums">
            {index + 1}
          </span>
        )}
      </div>
    </div>
  );
}
