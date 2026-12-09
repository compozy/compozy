/**
 * `compare` block renderer (`_dx.md` §Block catalog (v1), US-024 AC-2 & EC-3).
 * Renders the production `@compozy/ui` `ImageCompare`: one stage with a divider that moves by
 * pointer and keyboard (ArrowLeft/Right, Home, End), and a size notice when sizes differ.
 */
import { AlertCircle } from "@compozy/ui/icons";

import { ImageCompare, Skeleton } from "@compozy/ui";

import type { CatalogCompareAsset } from "./catalog-types";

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

  return (
    <div className="min-w-0" data-slot="catalog-compare-block">
      <ImageCompare
        after={{
          src: after.asset,
          alt: `After: ${after.caption}`,
          label: "After",
          caption: after.caption,
          width: after.width,
          height: after.height,
        }}
        ariaLabel="Compare before and after"
        before={{
          src: before.asset,
          alt: `Before: ${before.caption}`,
          label: "Before",
          caption: before.caption,
          width: before.width,
          height: before.height,
        }}
        defaultValue={initialPosition}
      />
    </div>
  );
}
