import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Empty,
  ImageCompare,
  MediaStrip,
  type MediaStripItem,
} from "@compozy/ui";
import {
  ArrowRightLeft,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  Columns2,
  ImageIcon,
  Maximize2,
} from "@compozy/ui/icons";
import { useState } from "react";

import { usePanelBlockHost } from "../../hooks/use-panel-block-host";
import { PANEL_FOCUS_HANDLER, panelFocusArgs } from "../../lib/panel-events";
import { panelRefLabel } from "../../lib/panel-format";
import type { PanelBlock, PanelMedia, PanelMediaSeries } from "../../types";
import { PanelMediaViewer, type PanelMediaViewerItem } from "../panel-media-viewer";
import { PanelClockTime } from "./panel-clock-time";

interface StripImage extends PanelMediaViewerItem {
  media: PanelMedia;
  originalSrc: string | null;
}

function CaptureMeta({ media }: { media: PanelMedia }) {
  if (!media.meta && !media.time) return null;
  return (
    <span className="min-w-0 truncate">
      {media.meta}
      {media.meta && media.time ? " · " : null}
      {media.time ? <PanelClockTime iso={media.time} /> : null}
    </span>
  );
}

/** One side of a compare, drawn from the original capture; a missing one reads as an error. */
function compareSide(image: StripImage | undefined, label: string) {
  return {
    src: image?.originalSrc ?? "",
    alt: image?.caption ?? label,
    label,
    caption: image?.caption,
    timestamp: image?.media.time,
    state: image?.originalSrc ? ("ready" as const) : ("error" as const),
  };
}

/** The pair a compare shows: the selected image against the one before it (or after the first). */
function comparePair(selected: number, total: number): [number, number] {
  return selected > 0 ? [selected - 1, selected] : [0, Math.min(1, total - 1)];
}

function CapturePicker({
  images,
  selected,
  other,
  label,
  onSelect,
}: {
  images: readonly StripImage[];
  selected: number;
  other: number;
  label: string;
  onSelect: (index: number) => void;
}) {
  const image = images[selected];
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label={`${label} capture`}
        render={<Button className="min-w-0 flex-1 justify-between" size="xs" variant="secondary" />}
      >
        <span className="truncate">{image?.caption}</span>
        <ChevronDown aria-hidden="true" className="size-3 shrink-0" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="max-h-64 overflow-y-auto">
        {images.map((option, index) => (
          <DropdownMenuItem
            disabled={index === other}
            key={option.id}
            onClick={() => onSelect(index)}
          >
            <span className="min-w-0 flex-1 truncate">{option.caption}</span>
            {option.media.time ? <PanelClockTime iso={option.media.time} /> : null}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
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
  const [selected, setSelected] = useState<number | null>(null);
  const [pair, setPair] = useState<[number, number] | null>(null);
  const safeSelected = Math.min(selected ?? images.length - 1, images.length - 1);
  const canCompare = images.length >= 2;
  const isComparing = pair !== null && canCompare;
  const [beforeIndex, afterIndex] =
    pair && pair.every(index => index < images.length)
      ? pair
      : comparePair(safeSelected, images.length);
  const selectCapture = (index: number) => {
    setSelected(index);
    if (isComparing && index !== beforeIndex && index !== afterIndex) {
      setPair([beforeIndex, index]);
    }
  };
  const current = images[safeSelected];
  const stripItems: MediaStripItem[] = images.map((image, index) => ({
    id: image.id,
    src: image.src ?? undefined,
    alt: image.caption,
    timestamp: image.media.time,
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

  return (
    <section
      aria-label={`${series.title}, ${images.length} ${countWord}`}
      className="flex min-w-0 flex-col gap-3 border-t border-line-soft pt-5 first:border-t-0 first:pt-0"
      data-comparing={isComparing ? "true" : undefined}
      data-series-id={series.id}
    >
      <div className="flex min-w-0 items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-2">
          <ImageIcon className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
          <h3
            className="m-0 min-w-0 truncate text-item-title font-medium text-fg-strong"
            title={series.title}
          >
            {series.title}
          </h3>
        </div>
        {canCompare ? (
          <div className="flex shrink-0 items-center gap-1">
            <Button
              variant="quiet"
              size="icon-xs"
              aria-label="Previous capture"
              disabled={safeSelected === 0}
              onClick={() => selectCapture(safeSelected - 1)}
            >
              <ChevronLeft aria-hidden="true" />
            </Button>
            <span className="text-micro text-muted-foreground tabular-nums">
              {safeSelected + 1} / {images.length}
            </span>
            <Button
              variant="quiet"
              size="icon-xs"
              aria-label="Next capture"
              disabled={safeSelected === images.length - 1}
              onClick={() => selectCapture(safeSelected + 1)}
            >
              <ChevronRight aria-hidden="true" />
            </Button>
            <Button
              aria-pressed={isComparing}
              onClick={() => {
                setSelected(safeSelected);
                setPair(isComparing ? null : comparePair(safeSelected, images.length));
              }}
              size="xs"
              type="button"
              variant={isComparing ? "secondary" : "quiet"}
            >
              <Columns2 aria-hidden="true" className="size-3" />
              {isComparing ? "Comparing" : "Compare"}
            </Button>
          </div>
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
        featureLast={!isComparing}
        onSelectIndex={selectCapture}
        pairedIndex={isComparing ? (safeSelected === beforeIndex ? afterIndex : beforeIndex) : null}
        selectedIndex={safeSelected}
      />

      {current ? (
        <div className="flex min-w-0 items-center gap-2 text-micro text-muted-foreground">
          <div className="flex min-w-0 flex-1 flex-col gap-1">
            <span
              className="line-clamp-2 text-body text-fg [overflow-wrap:anywhere]"
              title={current.caption}
            >
              {current.caption}
            </span>
            <CaptureMeta media={current.media} />
          </div>
          <span className="ml-auto flex shrink-0 items-center gap-2">
            {current.media.ref ? (
              <RefButton blockId={blockId} refValue={current.media.ref} />
            ) : null}
            <Button onClick={() => onOpen(safeSelected)} size="xs" type="button" variant="quiet">
              <Maximize2 aria-hidden="true" className="size-3" /> Full size
            </Button>
          </span>
        </div>
      ) : null}

      {isComparing ? (
        <div className="flex min-w-0 flex-col gap-2 border-t border-line-soft pt-3">
          <div className="flex items-center gap-1.5">
            <CapturePicker
              images={images}
              label="Before"
              onSelect={index => {
                setSelected(index);
                setPair([index, afterIndex]);
              }}
              other={afterIndex}
              selected={beforeIndex}
            />
            <Button
              aria-label="Swap before and after captures"
              onClick={() => setPair([afterIndex, beforeIndex])}
              size="icon-xs"
              type="button"
              variant="quiet"
            >
              <ArrowRightLeft aria-hidden="true" className="size-3" />
            </Button>
            <CapturePicker
              images={images}
              label="After"
              onSelect={index => {
                setSelected(index);
                setPair([beforeIndex, index]);
              }}
              other={beforeIndex}
              selected={afterIndex}
            />
          </div>
          <ImageCompare
            after={compareSide(images[afterIndex], "After")}
            ariaLabel={`Compare ${series.title}`}
            before={compareSide(images[beforeIndex], "Before")}
            key={`${beforeIndex}-${afterIndex}`}
          />
        </div>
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
        originalSrc: assetUrl?.(entry.originals?.[index] ?? media.asset, attempts[id] ?? 0) ?? null,
      };
    });
  const retry = (image: PanelMediaViewerItem) =>
    setAttempts(prev => ({ ...prev, [image.id]: (prev[image.id] ?? 0) + 1 }));

  if (series.length === 0) {
    return (
      <div data-slot="panel-media-strip-block">
        <Empty
          description={block.text}
          icon={ImageIcon}
          size="compact"
          title={block.title || "No images yet."}
        />
      </div>
    );
  }

  const viewerSeries = viewer ? series.find(entry => entry.id === viewer.seriesId) : undefined;
  const viewerImages = viewerSeries
    ? imagesOf(viewerSeries).map(image => ({ ...image, src: image.originalSrc }))
    : [];
  return (
    <div className="flex min-w-0 flex-col gap-5" data-slot="panel-media-strip-block">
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
          renderDescription={image => <CaptureMeta media={image.media} />}
          title={viewerSeries.title}
        />
      ) : null}
    </div>
  );
}
