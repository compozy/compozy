import { formatMediaDimensions, type MediaItemState } from "./media-model";

export interface ImageDimensions {
  readonly width: number;
  readonly height: number;
}

export interface ImageCompareSide {
  readonly src: string;
  readonly alt: string;
  /** Short side name, such as "Earlier" or "Later". Shows on the stage corner and in the header. */
  readonly label: string;
  readonly caption?: string;
  /** ISO 8601 capture time, shown as a clock with the full time in a tooltip. */
  readonly timestamp?: string;
  /** `error` replaces the image with a hatched failure plate. */
  readonly state?: MediaItemState;
  /** Declared size. When absent, the decoded natural size is used. */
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

const DEFAULT_ASPECT = 16 / 10;
const MIN_ASPECT = 0.75;
const MAX_ASPECT = 2.4;

/** Clamps a divider percentage into `[0, 100]`, rounded to one decimal place. */
export function clampComparePercent(value: number): number {
  if (!Number.isFinite(value)) return 50;
  return Math.max(0, Math.min(100, Math.round(value * 10) / 10));
}

function knownDimensions(
  width: number | undefined,
  height: number | undefined,
  measured: ImageDimensions | null
): ImageDimensions | null {
  if (width && height && width > 0 && height > 0) return { width, height };
  if (measured && measured.width > 0 && measured.height > 0) return measured;
  return null;
}

/**
 * Resolves one stage for both images. Equal sizes fill the stage. Different sizes share the
 * bounding box of both and align at the top-left corner, each at its proportional size.
 */
export function resolveCompareBoxLayout(
  before: ImageCompareSide,
  after: ImageCompareSide,
  measuredBefore: ImageDimensions | null,
  measuredAfter: ImageDimensions | null
): CompareBoxLayout {
  const beforeSize = knownDimensions(before.width, before.height, measuredBefore);
  const afterSize = knownDimensions(after.width, after.height, measuredAfter);
  const labels = {
    beforeDimensionsLabel: formatMediaDimensions(beforeSize?.width, beforeSize?.height),
    afterDimensionsLabel: formatMediaDimensions(afterSize?.width, afterSize?.height),
  };
  const filled = {
    sizesDiffer: false,
    beforeWidthPct: 100,
    beforeHeightPct: 100,
    afterWidthPct: 100,
    afterHeightPct: 100,
    ...labels,
  };
  if (!beforeSize || !afterSize) return { ...filled, aspectRatio: DEFAULT_ASPECT };

  const maxWidth = Math.max(beforeSize.width, afterSize.width);
  const maxHeight = Math.max(beforeSize.height, afterSize.height);
  const aspectRatio = Math.max(MIN_ASPECT, Math.min(MAX_ASPECT, maxWidth / maxHeight));
  const sizesDiffer =
    beforeSize.width !== afterSize.width || beforeSize.height !== afterSize.height;
  if (!sizesDiffer) return { ...filled, aspectRatio };

  return {
    sizesDiffer: true,
    aspectRatio,
    beforeWidthPct: (beforeSize.width / maxWidth) * 100,
    beforeHeightPct: (beforeSize.height / maxHeight) * 100,
    afterWidthPct: (afterSize.width / maxWidth) * 100,
    afterHeightPct: (afterSize.height / maxHeight) * 100,
    ...labels,
  };
}
