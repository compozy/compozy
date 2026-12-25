"use client";
import type { Locale } from "@compozy/i18n";

import * as m from "@compozy/i18n/messages/ui_content";
import { useLocale } from "@compozy/i18n/react";
import { AlertCircle, CircleOff, ImageIcon, RefreshCw } from "../../icons";
import { cn } from "../../lib/utils";
import { Tooltip, TooltipContent, TooltipTrigger } from "../tooltip";
import { MEDIA_HATCH_STYLE, formatMediaClockTime, type MediaItemState } from "./media-model";
import { Time } from "./time";

export interface MediaStripItem {
  readonly id: string;
  readonly src?: string;
  readonly alt: string;
  readonly caption?: string;
  /** ISO 8601 capture time. The tile shows the clock; the tooltip shows the full time. */
  readonly timestamp?: string;
  /** Declared lifecycle. A `ready` item without `src` renders as unavailable. */
  readonly state?: MediaItemState;
  /** Short tag under the tile, such as "Before" or "After". It replaces the clock. */
  readonly tag?: string;
  readonly width?: number;
  readonly height?: number;
}

export type MediaStripTileScale = "regular" | "featured" | "solo";
export type MediaStripTileSelection = "none" | "selected" | "paired";

/** The effective tile state: a runtime load failure turns `ready` into `error`. */
function resolveMediaStripTileState(item: MediaStripItem, runtimeFailed: boolean): MediaItemState {
  const declared = item.state ?? "ready";
  if (declared === "ready" && runtimeFailed) return "error";
  if (declared === "ready" && !item.src) return "unavailable";
  return declared;
}

const STATE_SUFFIX = {
  ready: () => "",
  loading: m.ui_content_loading_2,
  unavailable: m.ui_content_unavailable_2,
  error: m.ui_content_failed_to_load,
} satisfies Record<MediaItemState, () => string>;

const WIDTH_CLASS: Record<MediaStripTileScale, string> = {
  regular: "w-17",
  featured: "w-32",
  solo: "w-44",
};

function TileCanvas({
  item,
  state,
  featured,
  onImageError,
}: {
  item: MediaStripItem;
  state: MediaItemState;
  featured: boolean;
  onImageError: () => void;
}) {
  const locale = useLocale();
  if (state === "loading") {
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
        <span className="sr-only">{m.ui_content_loading_image({}, { locale })}</span>
      </span>
    );
  }
  if (state === "error") {
    return (
      <span
        className={cn(
          "flex size-full items-center justify-center gap-1 px-1 text-center text-muted-foreground",
          featured ? "flex-col pb-5" : "items-start pt-1"
        )}
        style={MEDIA_HATCH_STYLE}
      >
        <AlertCircle aria-hidden="true" className="size-3 shrink-0 text-destructive" />
        <span className={featured ? "text-micro leading-none font-medium text-fg" : "sr-only"}>
          {m.ui_content_failed_to_load_2({}, { locale })}
        </span>
      </span>
    );
  }
  if (state === "unavailable" || !item.src) {
    return (
      <span
        className="flex size-full flex-col items-center justify-center gap-1 px-1.5 text-center text-subtle"
        style={MEDIA_HATCH_STYLE}
      >
        <CircleOff aria-hidden="true" className="size-3.5 shrink-0" />
        <span className="text-micro leading-tight">
          {m.ui_content_unavailable_3({}, { locale })}
        </span>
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

function TileRail({ first, last, emphasis }: { first: boolean; last: boolean; emphasis: string }) {
  return (
    <div aria-hidden="true" className="relative mt-1 flex h-2 items-center">
      {!first ? (
        <span className="absolute top-1/2 right-1/2 -left-1 h-px -translate-y-1/2 bg-line" />
      ) : null}
      {!last ? (
        <span className="absolute top-1/2 -right-1 left-1/2 h-px -translate-y-1/2 bg-line" />
      ) : null}
      <span
        className={cn(
          "relative z-10 mx-auto rounded-pill border transition-colors duration-fast ease-out",
          emphasis
        )}
      />
    </div>
  );
}

function TileFoot({
  item,
  index,
  selected,
}: {
  item: MediaStripItem;
  index: number;
  selected: boolean;
}) {
  const locale = useLocale();
  if (!item.tag && !item.timestamp) {
    return (
      <span className="truncate text-micro leading-none text-subtle tabular-nums">{index + 1}</span>
    );
  }
  const trigger = item.tag ? (
    <span
      className="cursor-default truncate rounded-xxs text-micro leading-none font-medium text-fg-strong outline-none focus-visible:shadow-focus-ring"
      data-slot="media-strip-tag"
      tabIndex={selected ? 0 : -1}
    />
  ) : (
    <time
      className={cn(
        "cursor-default truncate rounded-xxs text-micro leading-none tabular-nums outline-none focus-visible:shadow-focus-ring",
        selected ? "font-medium text-fg" : "text-subtle"
      )}
      data-slot="time"
      dateTime={item.timestamp}
      tabIndex={selected ? 0 : -1}
    />
  );
  return (
    <Tooltip>
      <TooltipTrigger render={trigger}>
        {item.tag ?? formatMediaClockTime(item.timestamp ?? "", locale)}
      </TooltipTrigger>
      <TooltipContent>
        {item.timestamp ? (
          <span className="flex items-center gap-1.5">
            {item.tag ? (
              <>
                <span>{item.tag}</span>
                <span aria-hidden="true">·</span>
              </>
            ) : null}
            <Time iso={item.timestamp} mode="absolute" />
          </span>
        ) : (
          item.tag
        )}
      </TooltipContent>
    </Tooltip>
  );
}

export interface MediaStripTileProps {
  item: MediaStripItem;
  index: number;
  total: number;
  selection: MediaStripTileSelection;
  scale: MediaStripTileScale;
  runtimeFailed: boolean;
  hideFoot: boolean;
  tileRef: (el: HTMLButtonElement | null) => void;
  onSelect: () => void;
  onActivate: () => void;
  onImageError: () => void;
  onRetry?: () => void;
  onHoverChange?: (hovering: boolean) => void;
}

function tileDotClass(selection: MediaStripTileSelection, featured: boolean): string {
  if (selection !== "none") return "size-2 border-canvas bg-fg-strong";
  return featured ? "size-1.5 border-line-strong bg-fg-2" : "size-1.5 border-line-strong bg-canvas";
}

const TILE_FRAME_CLASS: Record<MediaStripTileSelection, string> = {
  selected: "border-line-strong ring-1 ring-line-strong",
  paired: "border-line-strong opacity-95",
  none: "border-line opacity-85 hover:border-line-strong hover:opacity-100",
};

function tileLabel(
  item: MediaStripItem,
  index: number,
  total: number,
  state: MediaItemState,
  locale: Locale
) {
  const tag = item.tag ? `${item.tag}, ` : "";
  return m.ui_content_media_item(
    {
      tag,
      caption: item.caption ?? item.alt,
      position: index + 1,
      total,
      suffix: STATE_SUFFIX[state]({}, { locale }),
    },
    { locale }
  );
}

function TileRetryButton({ name, onRetry }: { name: string; onRetry: () => void }) {
  const locale = useLocale();
  return (
    <button
      aria-label={m.ui_content_retry_loading({ name }, { locale })}
      className="absolute bottom-1 left-1/2 inline-flex h-4.5 -translate-x-1/2 items-center gap-0.5 rounded-xxs border border-line bg-popover px-1.5 text-micro leading-none font-medium text-fg shadow-card outline-none transition-colors duration-fast ease-out hover:bg-surface-2 hover:text-fg-strong focus-visible:shadow-focus-ring"
      data-slot="media-strip-retry"
      onClick={onRetry}
      type="button"
    >
      <RefreshCw aria-hidden="true" className="size-2.5" />
      <span>{m.ui_content_retry({}, { locale })}</span>
    </button>
  );
}

/** One thumbnail of `MediaStrip`: the image or its state plate, the rail dot, and the foot label. */
export function MediaStripTile({
  item,
  index,
  total,
  selection,
  scale,
  runtimeFailed,
  hideFoot,
  tileRef,
  onSelect,
  onActivate,
  onImageError,
  onRetry,
  onHoverChange,
}: MediaStripTileProps) {
  const locale = useLocale();
  const state = resolveMediaStripTileState(item, runtimeFailed);
  const selected = selection === "selected";
  const featured = scale !== "regular";
  const hover = (hovering: boolean) => onHoverChange?.(hovering);

  return (
    <div
      className={cn("group/tile relative flex shrink-0 flex-col items-stretch", WIDTH_CLASS[scale])}
      data-featured={featured ? "true" : undefined}
      data-selected={selected ? "true" : undefined}
      data-slot="media-strip-item"
      data-state={state}
    >
      <div className="relative">
        <button
          aria-current={selected ? "true" : undefined}
          aria-label={tileLabel(item, index, total, state, locale)}
          className={cn(
            "relative block aspect-[16/10] w-full overflow-hidden rounded-sm border bg-sunken text-left outline-none",
            "transition-[border-color,opacity,box-shadow] duration-fast ease-out",
            "focus-visible:shadow-focus-ring",
            TILE_FRAME_CLASS[selection]
          )}
          data-slot="media-strip-tile"
          onBlur={() => hover(false)}
          onClick={onSelect}
          onDoubleClick={state === "ready" ? onActivate : undefined}
          onFocus={() => hover(true)}
          onMouseEnter={() => hover(true)}
          onMouseLeave={() => hover(false)}
          ref={tileRef}
          tabIndex={selected ? 0 : -1}
          type="button"
        >
          <TileCanvas featured={featured} item={item} onImageError={onImageError} state={state} />
        </button>
        {state === "error" && onRetry ? (
          <TileRetryButton name={item.caption ?? item.alt} onRetry={onRetry} />
        ) : null}
      </div>
      <TileRail
        emphasis={tileDotClass(selection, featured)}
        first={index === 0}
        last={index === total - 1}
      />
      <div
        className={cn(
          "mt-0.5 flex h-4 items-center justify-center gap-1 px-0.5 transition-opacity duration-fast ease-out",
          hideFoot && "pointer-events-none opacity-0"
        )}
      >
        <TileFoot index={index} item={item} selected={selected} />
      </div>
    </div>
  );
}
