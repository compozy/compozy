/**
 * `media_strip` block renderer (`_dx.md` §Block catalog (v1), US-034).
 * One filmstrip rail per series with captions, metadata, hatched loading and failed-image
 * states with working Retry (Worqio `ui/media-frame.tsx`), and full-size viewer `Dialog`
 * composing `@compozy/ui` `FileImagePreview` with Next/Previous navigation.
 */
import { AlertCircle, ChevronLeft, ChevronRight, ImageIcon, RotateCcw } from "@compozy/ui/icons";
import { useState } from "react";

import {
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  Eyebrow,
  FileImagePreview,
  Skeleton,
  toast,
} from "@compozy/ui";

import { NumberTicker } from "../number-ticker";
import { CatalogClockTime } from "./catalog-time";
import type { CatalogMediaItem, CatalogMediaSeries } from "./catalog-types";

export interface MediaStripBlockProps {
  series: readonly CatalogMediaSeries[];
  loading?: boolean;
  error?: string;
}

const HATCH_CLASS =
  "bg-[repeating-linear-gradient(135deg,var(--color-surface-2)_0_5px,transparent_5px_10px)]";

export function MediaStripBlock({ series, loading = false, error }: MediaStripBlockProps) {
  const [retriedIds, setRetriedIds] = useState<Record<string, boolean>>({});
  const [viewer, setViewer] = useState<{ seriesId: string; index: number } | null>(null);

  if (loading) {
    return (
      <div aria-busy="true" className="flex flex-col gap-3" data-slot="catalog-media-strip-block">
        <Skeleton className="h-4 w-40" />
        <div className="flex gap-2.5 overflow-hidden">
          <Skeleton className="h-32 w-40 shrink-0 rounded-md" />
          <Skeleton className="h-32 w-40 shrink-0 rounded-md" />
          <Skeleton className="h-32 w-40 shrink-0 rounded-md" />
        </div>
      </div>
    );
  }

  if (error) {
    return (
      <div
        className="flex items-center gap-2 rounded-md border border-line bg-destructive-tint px-3 py-2.5 text-meta text-destructive"
        data-slot="catalog-media-strip-block"
        role="alert"
      >
        <AlertCircle aria-hidden="true" className="size-4 shrink-0" />
        <span>{error}</span>
      </div>
    );
  }

  const activeSeries = viewer ? (series.find(s => s.id === viewer.seriesId) ?? null) : null;
  const readyItems: CatalogMediaItem[] = activeSeries
    ? activeSeries.items.filter(item => {
        if (item.loading) return false;
        const resolvedSrc = retriedIds[item.id] ? (item.retryAsset ?? item.asset) : item.asset;
        return Boolean(resolvedSrc) && (!item.failed || Boolean(retriedIds[item.id]));
      })
    : [];
  const activeViewerItem =
    viewer && readyItems.length > 0
      ? (readyItems[Math.max(0, Math.min(viewer.index, readyItems.length - 1))] ?? null)
      : null;

  const openViewer = (seriesId: string, itemId: string) => {
    const targetSeries = series.find(s => s.id === seriesId);
    if (!targetSeries) return;
    const ready = targetSeries.items.filter(item => {
      if (item.loading) return false;
      const src = retriedIds[item.id] ? (item.retryAsset ?? item.asset) : item.asset;
      return Boolean(src) && (!item.failed || Boolean(retriedIds[item.id]));
    });
    const idx = ready.findIndex(item => item.id === itemId);
    if (idx >= 0) setViewer({ seriesId, index: idx });
  };

  return (
    <div className="flex min-w-0 flex-col gap-3.5" data-slot="catalog-media-strip-block">
      {series.map(group => (
        <section
          className="flex min-w-0 flex-col gap-2 border-t border-line-soft pt-3 first:border-t-0 first:pt-0"
          key={group.id}
        >
          <div className="flex items-center justify-between gap-2">
            <Eyebrow className="text-muted-foreground">{group.title}</Eyebrow>
            <span className="text-micro text-subtle tabular-nums">
              <NumberTicker value={group.items.length} />{" "}
              {group.items.length === 1 ? "capture" : "captures"}
            </span>
          </div>

          <div className="flex gap-2.5 overflow-x-auto pb-1">
            {group.items.map(item => {
              const recovered = Boolean(retriedIds[item.id]);
              const isFailed = Boolean(item.failed) && !recovered;
              const isLoading = Boolean(item.loading);
              const resolvedSrc = recovered ? (item.retryAsset ?? item.asset) : item.asset;

              return (
                <figure
                  className="m-0 flex w-36 shrink-0 flex-col gap-1"
                  data-media-id={item.id}
                  key={item.id}
                >
                  {isLoading ? (
                    <div
                      aria-busy="true"
                      aria-label={`${item.caption}: loading`}
                      className={`flex h-24 w-full flex-col items-center justify-center gap-1 rounded-md border border-line bg-canvas-soft text-micro text-subtle ${HATCH_CLASS}`}
                      role="img"
                    >
                      <ImageIcon aria-hidden="true" className="size-4 text-faint" />
                      <span>Loading…</span>
                    </div>
                  ) : isFailed ? (
                    <div
                      aria-label={`${item.caption}: failed to load`}
                      className={`flex h-24 w-full flex-col items-center justify-center gap-1.5 rounded-md border border-line bg-canvas-soft px-2 text-center ${HATCH_CLASS}`}
                      role="group"
                    >
                      <span className="text-micro text-destructive">Couldn't load image</span>
                      <Button
                        onClick={() => setRetriedIds(prev => ({ ...prev, [item.id]: true }))}
                        size="xs"
                        type="button"
                        variant="secondary"
                      >
                        <RotateCcw aria-hidden="true" className="size-3" />
                        Retry
                      </Button>
                    </div>
                  ) : (
                    <button
                      aria-label={`Open ${item.caption}`}
                      className="group relative h-24 w-full overflow-hidden rounded-md border border-line bg-sunken outline-none transition-colors duration-fast ease-out hover:border-line-strong focus-visible:shadow-focus-ring"
                      onClick={() => openViewer(group.id, item.id)}
                      type="button"
                    >
                      <img
                        alt={item.caption}
                        className="h-full w-full object-contain"
                        src={resolvedSrc}
                      />
                    </button>
                  )}

                  <figcaption className="flex min-w-0 flex-col gap-0.5 px-0.5">
                    <span className="truncate text-meta font-medium text-fg" title={item.caption}>
                      {item.caption}
                    </span>
                    <span className="flex items-center gap-1.5 text-micro text-subtle">
                      <span className="min-w-0 truncate">{item.meta}</span>
                      {item.ref !== undefined ? (
                        <button
                          className="ml-auto shrink-0 font-mono text-mono-id text-brand-strong outline-none hover:underline focus-visible:shadow-focus-ring"
                          onClick={() => toast.message(`Jumped to entry #${item.ref}`)}
                          type="button"
                        >
                          #{item.ref}
                        </button>
                      ) : item.takenAt ? (
                        <CatalogClockTime
                          className="ml-auto shrink-0 text-micro text-subtle"
                          iso={item.takenAt}
                        />
                      ) : null}
                    </span>
                  </figcaption>
                </figure>
              );
            })}
          </div>
        </section>
      ))}

      <Dialog
        onOpenChange={open => (!open ? setViewer(null) : undefined)}
        open={Boolean(activeViewerItem)}
      >
        <DialogContent className="max-w-3xl">
          {activeViewerItem && viewer ? (
            <>
              <DialogHeader>
                <DialogTitle>{activeViewerItem.caption}</DialogTitle>
                <DialogDescription>
                  {activeSeries?.title} · {viewer.index + 1} of {readyItems.length}
                </DialogDescription>
              </DialogHeader>
              <div className="max-h-[60vh] overflow-hidden rounded-md border border-line bg-sunken">
                <FileImagePreview
                  alt={activeViewerItem.caption}
                  className="max-h-[58vh] p-3"
                  meta={activeViewerItem.meta}
                  src={
                    retriedIds[activeViewerItem.id]
                      ? (activeViewerItem.retryAsset ?? activeViewerItem.asset)
                      : activeViewerItem.asset
                  }
                />
              </div>
              <div className="flex items-center justify-between gap-2 pt-1">
                <Button
                  disabled={viewer.index <= 0}
                  onClick={() =>
                    setViewer(prev =>
                      prev ? { ...prev, index: Math.max(0, prev.index - 1) } : null
                    )
                  }
                  size="sm"
                  type="button"
                  variant="secondary"
                >
                  <ChevronLeft aria-hidden="true" className="size-3.5" />
                  Previous
                </Button>
                <Button
                  disabled={viewer.index >= readyItems.length - 1}
                  onClick={() =>
                    setViewer(prev =>
                      prev
                        ? { ...prev, index: Math.min(readyItems.length - 1, prev.index + 1) }
                        : null
                    )
                  }
                  size="sm"
                  type="button"
                  variant="secondary"
                >
                  Next
                  <ChevronRight aria-hidden="true" className="size-3.5" />
                </Button>
              </div>
            </>
          ) : null}
        </DialogContent>
      </Dialog>
    </div>
  );
}
