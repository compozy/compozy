/**
 * `split` block renderer (`_dx.md` §Block catalog (v1)).
 * Container-aware list-and-detail split: stacks cleanly in a 420-520 px panel and shifts to
 * side-by-side columns when the panel expands toward 75% width.
 */
import type { ReactNode } from "react";

import { Eyebrow } from "@compozy/ui";

import type { CatalogBlock } from "./catalog-types";

export interface SplitBlockProps {
  primaryTitle?: string;
  secondaryTitle?: string;
  primary: readonly CatalogBlock[];
  secondary: readonly CatalogBlock[];
  renderBlocks: (blocks: readonly CatalogBlock[]) => ReactNode;
}

export function SplitBlock({
  primaryTitle,
  secondaryTitle,
  primary,
  secondary,
  renderBlocks,
}: SplitBlockProps) {
  return (
    <div
      className="@container/block-split grid min-w-0 grid-cols-1 gap-3"
      data-slot="catalog-split-block"
    >
      <div className="grid min-w-0 grid-cols-1 gap-3 @min-[38rem]/block-split:grid-cols-[minmax(0,1fr)_minmax(0,1fr)] @min-[38rem]/block-split:items-start">
        <div className="flex min-w-0 flex-col gap-2">
          {primaryTitle ? (
            <Eyebrow className="text-muted-foreground">{primaryTitle}</Eyebrow>
          ) : null}
          {renderBlocks(primary)}
        </div>
        <div className="flex min-w-0 flex-col gap-2.5 rounded-lg border border-line bg-canvas-soft p-3">
          {secondaryTitle ? (
            <Eyebrow className="text-muted-foreground">{secondaryTitle}</Eyebrow>
          ) : null}
          {renderBlocks(secondary)}
        </div>
      </div>
    </div>
  );
}
