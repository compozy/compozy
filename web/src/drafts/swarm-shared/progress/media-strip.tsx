/**
 * Generic `MediaStrip` primitive (`_uiux.md` §Component plan).
 * Horizontal filmstrip with roving arrow-key focus, horizontal-only scroll reveal,
 * left/right overflow edge fades, clip-safe time labels, lazy thumbnails, and
 * Worqio `MediaFrame` hatched error/loading states.
 * Contains zero domain-specific wording so it can graduate directly into `@compozy/ui`.
 */
import "../swarm.css";

import type { CSSProperties } from "react";

import { cn } from "@compozy/ui";

import { useMediaStripRoving } from "./hooks/use-media-strip-roving";
import type { MediaStripItem } from "./media-strip-model";
import { MediaStripTile } from "./media-strip-tile";

export type { MediaStripItem, MediaStripItemState } from "./media-strip-model";

export interface MediaStripProps {
  items: readonly MediaStripItem[];
  /** Controlled 0-based selected index (clamped safely to the item range). */
  selectedIndex?: number;
  defaultSelectedIndex?: number;
  onSelectIndex?: (index: number, item: MediaStripItem) => void;
  /** Fired on Enter/Space or double-click on a ready thumbnail (e.g. open full viewer). */
  onActivateItem?: (index: number, item: MediaStripItem) => void;
  /** Fired when the user activates Retry on a failed thumbnail. */
  onRetryItem?: (item: MediaStripItem) => void;
  /** Optional secondary index highlighted alongside the selection (e.g. compare anchor). */
  pairedIndex?: number | null;
  /** Render the rightmost (newest) item larger than earlier items. Defaults to `false`. */
  featureLast?: boolean;
  /** Accessible name for the horizontal strip container. */
  ariaLabel: string;
  /** Optional hover/focus notification for cross-highlighting. */
  onHoverIndex?: (index: number | null) => void;
  className?: string;
}

function edgeMaskStyle(canScrollLeft: boolean, canScrollRight: boolean): CSSProperties | undefined {
  if (canScrollLeft && canScrollRight) {
    return {
      maskImage:
        "linear-gradient(to right, transparent 0, transparent 4px, black 34px, black calc(100% - 34px), transparent calc(100% - 4px), transparent 100%)",
    };
  }
  if (canScrollLeft) {
    return {
      maskImage: "linear-gradient(to right, transparent 0, transparent 4px, black 38px, black 100%)",
    };
  }
  if (canScrollRight) {
    return {
      maskImage: "linear-gradient(to right, black 0, black calc(100% - 32px), transparent 100%)",
    };
  }
  return undefined;
}

export function MediaStrip({
  items,
  selectedIndex,
  defaultSelectedIndex,
  onSelectIndex,
  onActivateItem,
  onRetryItem,
  pairedIndex = null,
  featureLast = false,
  ariaLabel,
  onHoverIndex,
  className,
}: MediaStripProps) {
  const {
    stripRef,
    canScrollLeft,
    canScrollRight,
    clippedIds,
    activeIndex,
    failedSrcs,
    registerTile,
    selectAt,
    handleKeyDown,
    handleScroll,
    markSrcFailed,
    clearSrcFailed,
  } = useMediaStripRoving({
    items,
    selectedIndex,
    defaultSelectedIndex,
    onSelectIndex,
    onActivateItem,
  });

  if (items.length === 0) return null;

  const isSolo = featureLast && items.length === 1;
  const maskStyle = edgeMaskStyle(canScrollLeft, canScrollRight);

  return (
    <div
      aria-label={ariaLabel}
      className={cn(
        "flex items-end gap-2 overflow-x-auto pt-0.5 pb-1",
        "focus-within:outline-none [scrollbar-width:thin]",
        className
      )}
      data-slot="media-strip"
      onKeyDown={handleKeyDown}
      onScroll={handleScroll}
      ref={stripRef}
      role="group"
      style={maskStyle}
    >
      {items.map((item, idx) => {
        const runtimeFailed = Boolean(item.src && failedSrcs.has(item.src));
        const scale = isSolo ? "solo" : featureLast && idx === items.length - 1 ? "featured" : "regular";
        const selection = activeIndex === idx ? "selected" : pairedIndex === idx ? "paired" : "none";
        return (
          <MediaStripTile
            hideTimeLabel={clippedIds.has(item.id)}
            index={idx}
            item={item}
            key={item.id}
            onActivate={() => onActivateItem?.(idx, item)}
            onHoverChange={hovering => onHoverIndex?.(hovering ? idx : null)}
            onImageError={() => {
              if (item.src) markSrcFailed(item.src);
            }}
            onRetry={
              onRetryItem
                ? () => {
                    clearSrcFailed(item.src);
                    onRetryItem(item);
                  }
                : undefined
            }
            onSelect={() => selectAt(idx, false)}
            runtimeFailed={runtimeFailed}
            scale={scale}
            selection={selection}
            tileRef={registerTile(item.id)}
            total={items.length}
          />
        );
      })}
    </div>
  );
}
