import { Button, Empty, ImageCompare, MediaStrip, type MediaStripItem } from "@compozy/ui";
import { Columns2, ImageIcon } from "@compozy/ui/icons";
import { useState } from "react";

import { PANEL_FOCUS_HANDLER, panelFocusArgs } from "../../lib/panel-events";
import type { PanelBlock, PanelMedia, PanelMediaSeries } from "../../types";
import { PanelMediaViewer, type PanelMediaViewerItem } from "../panel-media-viewer";
import { usePanelBlockHost } from "./panel-block-context";

interface StripImage extends PanelMediaViewerItem {
  media: PanelMedia;
}

/** A `ref` reads as a number when it is one (`#12`), else as given. */
export function panelRefLabel(ref: string): string {
  return /^\d+$/.test(ref) ? `#${ref}` : ref;
}

/** The pair a compare shows: the selected image against the one before it (or after the first). */
function comparePair(selected: number, total: number): [number, number] {
  return selected > 0 ? [selected - 1, selected] : [0, Math.min(1, total - 1)];
}

function RefButton({ blockId, refValue }: { blockId?: string; refValue: string }) {
  const { sendEvent } = usePanelBlockHost();
  if (!sendEvent)
    return <span className="shrink-0 font-mono text-mono-id">{panelRefLabel(refValue)}</span>;
  return (
    <button
      aria-label={`Go to ${panelRefLabel(refValue)}`}
      className="shrink-0 rounded-xs font-mono text-mono-id text-brand-strong outline-none hover:underline focus-visible:shadow-focus-ring"
      onClick={() => sendEvent(PANEL_FOCUS_HANDLER, panelFocusArgs(blockId, { ref: refValue }))}
      type="button"
    >
      {panelRefLabel(refValue)}
    </button>
  );
}

function SeriesRail({
  blockId,
  series,
  images,
  onOpen,
  onRetry,
}: {
  blockId?: string;
  series: PanelMediaSeries;
  images: readonly StripImage[];
  onOpen: (index: number) => void;
  onRetry: (image: StripImage) => void;
}) {
  const [selected, setSelected] = useState(images.length - 1);
  const [comparing, setComparing] = useState(false);
  const safeSelected = Math.max(0, Math.min(selected, images.length - 1));
  const canCompare = images.length >= 2;
  const isComparing = comparing && canCompare;
  const [beforeIndex, afterIndex] = comparePair(safeSelected, images.length);
  const current = images[safeSelected];
  const stripItems: MediaStripItem[] = images.map((image, index) => ({
    id: image.id,
    src: image.src ?? undefined,
    alt: image.caption,
    caption: image.caption,
    state: image.src === null ? "unavailable" : "ready",
    tag: isComparing
      ? index === beforeIndex
        ? "Before"
        : index === afterIndex
          ? "After"
          : undefined
      : undefined,
  }));
  const countWord = images.length === 1 ? "image" : "images";
  const side = (image: StripImage | undefined, label: string) => ({
    src: image?.src ?? "",
    alt: image?.caption ?? label,
    label,
    caption: image?.caption,
    state: image?.src ? ("ready" as const) : ("error" as const),
  });

  return (
    <section
      aria-label={`${series.title}, ${images.length} ${countWord}`}
      className="flex min-w-0 flex-col gap-1.5 border-t border-line-soft pt-3 first:border-t-0 first:pt-0"
      data-comparing={isComparing ? "true" : undefined}
      data-series-id={series.id}
    >
      <div className="flex min-w-0 items-center justify-between gap-2">
        <div className="flex min-w-0 items-baseline gap-1.5">
          <h3
            className="m-0 min-w-0 truncate text-item-title font-medium text-fg-strong"
            title={series.title}
          >
            {series.title}
          </h3>
          <span className="shrink-0 text-micro text-subtle tabular-nums">
            {images.length} {countWord}
          </span>
        </div>
        {canCompare ? (
          <Button
            aria-pressed={isComparing}
            onClick={() => setComparing(prev => !prev)}
            size="xs"
            type="button"
            variant={isComparing ? "secondary" : "quiet"}
          >
            <Columns2 aria-hidden="true" className="size-3" />
            {isComparing ? "Comparing" : "Compare"}
          </Button>
        ) : null}
      </div>

      <MediaStrip
        ariaLabel={`${series.title} images`}
        items={stripItems}
        onActivateItem={index => onOpen(index)}
        onRetryItem={item => {
          const image = images.find(entry => entry.id === item.id);
          if (image) onRetry(image);
        }}
        onSelectIndex={setSelected}
        pairedIndex={isComparing ? beforeIndex : null}
        selectedIndex={safeSelected}
      />

      {current ? (
        <div className="flex min-w-0 items-center gap-2 text-micro text-muted-foreground">
          <span className="min-w-0 truncate font-medium text-fg" title={current.caption}>
            {current.caption}
          </span>
          {current.media.meta ? (
            <span className="min-w-0 truncate">{current.media.meta}</span>
          ) : null}
          <span className="ml-auto flex shrink-0 items-center gap-2">
            {current.media.ref ? (
              <RefButton blockId={blockId} refValue={current.media.ref} />
            ) : null}
            <Button onClick={() => onOpen(safeSelected)} size="xs" type="button" variant="quiet">
              Full size
            </Button>
          </span>
        </div>
      ) : null}

      {isComparing ? (
        <ImageCompare
          after={side(images[afterIndex], "After")}
          ariaLabel={`Compare ${series.title}`}
          before={side(images[beforeIndex], "Before")}
          key={`${beforeIndex}-${afterIndex}`}
        />
      ) : null}
    </section>
  );
}

/**
 * `media_strip`: image series from extension storage (US-024, US-034). Each series is a strip,
 * newest last, with a compare toggle from two images on and a full-size viewer. Images load only
 * through the host's asset route; any other reference shows a placeholder.
 */
export function MediaStripBlock({ block }: { block: PanelBlock }) {
  const { assetUrl } = usePanelBlockHost();
  const [attempts, setAttempts] = useState<Readonly<Record<string, number>>>({});
  const [viewer, setViewer] = useState<{ seriesId: string; index: number } | null>(null);
  const series = (block.series ?? []).filter(entry => entry.items.length > 0);

  const imagesOf = (entry: PanelMediaSeries): StripImage[] =>
    entry.items.map((media, index) => {
      const id = `${entry.id}:${index}`;
      return {
        id,
        media,
        caption: media.caption || media.meta || `Image ${index + 1}`,
        src: assetUrl?.(media.asset, attempts[id] ?? 0) ?? null,
      };
    });
  const retry = (image: PanelMediaViewerItem) =>
    setAttempts(prev => ({ ...prev, [image.id]: (prev[image.id] ?? 0) + 1 }));

  if (series.length === 0) {
    return (
      <div data-slot="panel-media-strip-block">
        <Empty icon={ImageIcon} size="compact" title="No images yet." />
      </div>
    );
  }

  const viewerSeries = viewer ? series.find(entry => entry.id === viewer.seriesId) : undefined;
  const viewerImages = viewerSeries ? imagesOf(viewerSeries) : [];
  return (
    <div className="flex min-w-0 flex-col gap-3.5" data-slot="panel-media-strip-block">
      {series.map(entry => (
        <SeriesRail
          blockId={block.id}
          images={imagesOf(entry)}
          key={entry.id}
          onOpen={index => setViewer({ seriesId: entry.id, index })}
          onRetry={retry}
          series={entry}
        />
      ))}
      {viewerSeries && viewer ? (
        <PanelMediaViewer
          index={viewer.index}
          items={viewerImages}
          onIndexChange={index => setViewer({ seriesId: viewerSeries.id, index })}
          onOpenChange={open => {
            if (!open) setViewer(null);
          }}
          onRetry={retry}
          open
          renderActions={image =>
            image.media.ref ? <RefButton blockId={block.id} refValue={image.media.ref} /> : null
          }
          renderDescription={image => (image.media.meta ? <span>{image.media.meta}</span> : null)}
          title={viewerSeries.title}
        />
      ) : null}
    </div>
  );
}
