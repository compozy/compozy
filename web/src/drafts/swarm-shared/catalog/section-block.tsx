/**
 * `section` block renderer (`_dx.md` §Block catalog (v1)).
 * Flat hairline-separated section (no nested card box) with optional collapse,
 * loading skeleton, and calm inline error with Retry.
 */
import { AlertCircle, ChevronRight, RotateCcw } from "@compozy/ui/icons";
import { useState, type ReactNode } from "react";

import { Button, Eyebrow, Skeleton, cn } from "@compozy/ui";

import type { CatalogBlock } from "./catalog-types";

export interface SectionBlockProps {
  title?: string;
  collapsed?: boolean;
  loading?: boolean;
  error?: string;
  blocks: readonly CatalogBlock[];
  renderBlocks: (blocks: readonly CatalogBlock[]) => ReactNode;
}

export function SectionBlock({
  title,
  collapsed: initialCollapsed = false,
  loading = false,
  error: initialError,
  blocks,
  renderBlocks,
}: SectionBlockProps) {
  const [collapsed, setCollapsed] = useState(initialCollapsed);
  const [recovered, setRecovered] = useState(false);
  const effectiveError = recovered ? undefined : initialError;

  return (
    <section
      className="flex min-w-0 flex-col gap-1.5 border-t border-line-soft pt-2.5 first:border-t-0 first:pt-0"
      data-slot="catalog-section-block"
    >
      {title ? (
        <button
          aria-expanded={!collapsed}
          className="group flex w-full items-center gap-1.5 rounded-sm text-left outline-none focus-visible:shadow-focus-ring"
          onClick={() => setCollapsed(prev => !prev)}
          type="button"
        >
          <ChevronRight
            aria-hidden="true"
            className={cn(
              "size-3.5 shrink-0 text-subtle transition-transform duration-fast ease-out motion-reduce:transition-none",
              !collapsed && "rotate-90"
            )}
          />
          <Eyebrow className="text-muted-foreground group-hover:text-fg">{title}</Eyebrow>
        </button>
      ) : null}

      {!collapsed ? (
        loading ? (
          <div aria-busy="true" className="flex flex-col gap-2 py-1">
            <Skeleton className="h-9 w-full rounded-md" />
            <Skeleton className="h-9 w-full rounded-md" />
          </div>
        ) : effectiveError ? (
          <div
            className="flex items-center justify-between gap-2 rounded-md border border-line bg-destructive-tint px-3 py-2 text-meta text-destructive"
            role="alert"
          >
            <span className="flex min-w-0 items-center gap-2">
              <AlertCircle aria-hidden="true" className="size-3.5 shrink-0" />
              <span className="min-w-0 flex-1">{effectiveError}</span>
            </span>
            <Button onClick={() => setRecovered(true)} size="xs" type="button" variant="secondary">
              <RotateCcw aria-hidden="true" className="size-3" />
              Retry
            </Button>
          </div>
        ) : (
          <div className="flex min-w-0 flex-col gap-2">{renderBlocks(blocks)}</div>
        )
      ) : null}
    </section>
  );
}
