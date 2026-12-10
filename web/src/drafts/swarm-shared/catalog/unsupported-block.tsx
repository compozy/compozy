/**
 * Unsupported block fallback renderer (US-032 AC-1).
 * When an unknown block provides a `fallback` block, renders the fallback cleanly with a
 * quiet host caption; otherwise renders a calm dashed placeholder naming the unknown type.
 */
import { Blocks } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import type { CatalogBlock } from "./catalog-types";

export interface UnsupportedBlockProps {
  unknownType: string;
  reason?: string;
  fallback?: CatalogBlock;
  renderBlock?: (block: CatalogBlock) => ReactNode;
}

export function UnsupportedBlock({
  unknownType,
  reason,
  fallback,
  renderBlock,
}: UnsupportedBlockProps) {
  if (fallback && renderBlock) {
    return (
      <div
        className="flex flex-col gap-0.5 rounded-lg border border-dashed border-line bg-canvas-soft px-2.5 py-1.5"
        data-slot="catalog-unsupported-fallback"
      >
        <div className="flex items-center gap-1.5 text-micro text-subtle">
          <Blocks aria-hidden="true" className="size-3.5 shrink-0" />
          <span>
            Showing fallback for unsupported block{" "}
            <code className="rounded-xxs bg-code-bg px-1 py-0.5 font-mono text-mono-id text-fg-2">
              {unknownType}
            </code>
          </span>
        </div>
        <div>{renderBlock(fallback)}</div>
      </div>
    );
  }

  return (
    <div
      className="flex items-start gap-2 rounded-lg border border-dashed border-line bg-canvas-soft px-2.5 py-1.5 text-meta text-muted-foreground"
      data-slot="catalog-unsupported-block"
    >
      <Blocks aria-hidden="true" className="mt-0.5 size-4 shrink-0 text-subtle" />
      <div className="flex min-w-0 flex-1 flex-col gap-0.5">
        <span className="font-medium text-fg">
          Unsupported block{" "}
          <code className="ml-1 rounded-xxs bg-code-bg px-1.5 py-0.5 font-mono text-mono-id text-fg-2">
            {unknownType}
          </code>
        </span>
        <span className="text-micro text-subtle">
          {reason ??
            "This host version cannot render this block type and no fallback was declared."}
        </span>
      </div>
    </div>
  );
}
