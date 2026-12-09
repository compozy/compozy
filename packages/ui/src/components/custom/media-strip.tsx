"use client";

import type { CSSProperties } from "react";

import { cn } from "../../lib/utils";
import { useMediaStripRoving } from "./hooks/use-media-strip-roving";
import type { MediaItemState } from "./media-model";
import { MediaStripTile, type MediaStripItem } from "./media-strip-tile";

export type { MediaStripItem } from "./media-strip-tile";
export type MediaStripItemState = MediaItemState;

export interface MediaStripProps {
  items: readonly MediaStripItem[];
  /** Controlled 0-based selection, clamped to the item range. Defaults to the last item. */
  selectedIndex?: number;
  defaultSelectedIndex?: number;
  onSelectIndex?: (index: number, item: MediaStripItem) => void;
  /** Enter, Space or double-click on a ready thumbnail, for example to open a full-size viewer. */
  onActivateItem?: (index: number, item: MediaStripItem) => void;
  /** Shows Retry on a failed thumbnail. */
  onRetryItem?: (item: MediaStripItem) => void;
  /** A second highlighted index beside the selection, such as the other side of a comparison. */
  pairedIndex?: number | null;
  /** Draws the last (newest) item larger than the earlier items. */
  featureLast?: boolean;
  /** Accessible name of the strip. */
  ariaLabel: string;
  /** Hover and focus notification for cross-highlighting, `null` on leave. */
  onHoverIndex?: (index: number | null) => void;
  className?: string;
}

const MASK_BOTH =
  "linear-gradient(to right, transparent 0, transparent 4px, black 34px, black calc(100% - 34px), transparent calc(100% - 4px), transparent 100%)";
const MASK_LEFT =
  "linear-gradient(to right, transparent 0, transparent 4px, black 38px, black 100%)";
const MASK_RIGHT = "linear-gradient(to right, black 0, black calc(100% - 32px), transparent 100%)";

function edgeMaskStyle(left: boolean, right: boolean): CSSProperties | undefined {
  if (left && right) return { maskImage: MASK_BOTH };
  if (left) return { maskImage: MASK_LEFT };
  if (right) return { maskImage: MASK_RIGHT };
  return undefined;
}

/**
 * A horizontal filmstrip of image thumbnails with captions and one selection. One tab stop:
 * arrows, Home and End move the selection, Enter and Space activate it. Overflow edges fade,
 * clipped tiles hide their foot label, and loading, unavailable and failed images show
 * hatched plates.
 */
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
  const roving = useMediaStripRoving({
    items,
    selectedIndex,
    defaultSelectedIndex,
    onSelectIndex,
    onActivateItem,
  });

  if (items.length === 0) return null;

  const solo = featureLast && items.length === 1;

  return (
    <div
      aria-label={ariaLabel}
      className={cn(
        "flex items-end gap-2 overflow-x-auto pt-0.5 pb-1",
        "focus-within:outline-none [scrollbar-width:thin]",
        className
      )}
      data-slot="media-strip"
      onKeyDown={roving.handleKeyDown}
      onScroll={roving.handleScroll}
      ref={roving.stripRef}
      role="group"
      style={edgeMaskStyle(roving.canScrollLeft, roving.canScrollRight)}
    >
      {items.map((item, index) => (
        <MediaStripTile
          hideFoot={roving.clippedIds.has(item.id)}
          index={index}
          item={item}
          key={item.id}
          onActivate={() => onActivateItem?.(index, item)}
          onHoverChange={hovering => onHoverIndex?.(hovering ? index : null)}
          onImageError={() => {
            if (item.src) roving.markSrcFailed(item.src);
          }}
          onRetry={
            onRetryItem
              ? () => {
                  roving.clearSrcFailed(item.src);
                  onRetryItem(item);
                }
              : undefined
          }
          onSelect={() => roving.selectAt(index, false)}
          runtimeFailed={Boolean(item.src && roving.failedSrcs.has(item.src))}
          scale={solo ? "solo" : featureLast && index === items.length - 1 ? "featured" : "regular"}
          selection={
            roving.activeIndex === index ? "selected" : pairedIndex === index ? "paired" : "none"
          }
          tileRef={roving.registerTile(item.id)}
          total={items.length}
        />
      ))}
    </div>
  );
}
