/**
 * Pure geometry and sizing model for the generic `ImageCompare` primitive.
 * Handles percent clamping, dimension comparison, and top-left proportional fitting
 * when two images have different pixel dimensions.
 */
import { formatMediaDimensions, type MediaStripItemState } from "./media-strip-model";

export interface ImageDimensions {
  readonly width: number;
  readonly height: number;
}

export interface ImageCompareSide {
  readonly id?: string;
  readonly src: string;
  readonly alt: string;
  readonly label: string;
  /** Optional caption describing this capture. */
  readonly caption?: string;
  /** ISO 8601 timestamp rendered via `@compozy/ui` `<Time>`. */
  readonly timestamp?: string;
  /** Visual lifecycle state (renders a hatched fallback when `"error"` or `"loading"`). */
  readonly state?: MediaStripItemState;
  /** Declared dimensions; falls back to decoded image natural dimensions. */
  readonly width?: number;
  readonly height?: number;
}

export interface CompareBoxLayout {
  readonly sizesDiffer: boolean;
  readonly aspectRatio: number;
  readonly beforeWidthPct: number;
  readonly beforeHeightPct: number;
  readonly afterWidthPct: number;
  readonly afterHeightPct: number;
  readonly beforeDimensionsLabel: string | null;
  readonly afterDimensionsLabel: string | null;
}

/** Clamps a divider percentage into `[0, 100]` rounded to one decimal place. */
export function clampComparePercent(value: number): number {
  if (!Number.isFinite(value)) return 50;
  return Math.max(0, Math.min(100, Math.round(value * 10) / 10));
}

function validDimensions(
  declaredW?: number,
  declaredH?: number,
  measured?: ImageDimensions | null
): ImageDimensions | null {
  if (declaredW && declaredH && declaredW > 0 && declaredH > 0) {
    return { width: declaredW, height: declaredH };
  }
  if (measured && measured.width > 0 && measured.height > 0) {
    return measured;
  }
  return null;
}

/**
 * Resolves the shared stage aspect ratio and top-left proportional sizing for both sides.
 * When sizes match, both images fill 100% of the stage. When sizes differ, the stage fits
 * the maximum bounding box and aligns both images at the top-left corner `(0, 0)`.
 */
export function resolveCompareBoxLayout(
  before: ImageCompareSide,
  after: ImageCompareSide,
  measuredBefore: ImageDimensions | null,
  measuredAfter: ImageDimensions | null
): CompareBoxLayout {
  const beforeSize = validDimensions(before.width, before.height, measuredBefore);
  const afterSize = validDimensions(after.width, after.height, measuredAfter);
  const beforeDimensionsLabel = formatMediaDimensions(beforeSize?.width, beforeSize?.height);
  const afterDimensionsLabel = formatMediaDimensions(afterSize?.width, afterSize?.height);

  if (!beforeSize || !afterSize) {
    return {
      sizesDiffer: false,
      aspectRatio: 16 / 10,
      beforeWidthPct: 100,
      beforeHeightPct: 100,
      afterWidthPct: 100,
      afterHeightPct: 100,
      beforeDimensionsLabel,
      afterDimensionsLabel,
    };
  }

  const sizesDiffer =
    beforeSize.width !== afterSize.width || beforeSize.height !== afterSize.height;
  const maxWidth = Math.max(beforeSize.width, afterSize.width);
  const maxHeight = Math.max(beforeSize.height, afterSize.height);
  const rawAspect = maxWidth / maxHeight;
  const aspectRatio = Math.max(0.75, Math.min(2.4, rawAspect));

  if (!sizesDiffer) {
    return {
      sizesDiffer: false,
      aspectRatio,
      beforeWidthPct: 100,
      beforeHeightPct: 100,
      afterWidthPct: 100,
      afterHeightPct: 100,
      beforeDimensionsLabel,
      afterDimensionsLabel,
    };
  }

  return {
    sizesDiffer: true,
    aspectRatio,
    beforeWidthPct: (beforeSize.width / maxWidth) * 100,
    beforeHeightPct: (beforeSize.height / maxHeight) * 100,
    afterWidthPct: (afterSize.width / maxWidth) * 100,
    afterHeightPct: (afterSize.height / maxHeight) * 100,
    beforeDimensionsLabel,
    afterDimensionsLabel,
  };
}
