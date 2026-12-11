import {
  Button,
  cn,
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

/** The selected preview reuses the bounded thumbnail. Originals load in the viewer or comparison. */
function CapturePreview({
  image,
  onOpen,
  onRetry,
}: {
  image: StripImage;
  onOpen: () => void;
  onRetry: () => void;
}) {
  const [failed, setFailed] = useState(false);
  return (
    <div className="relative grid aspect-[16/10] w-full min-w-0 place-items-center overflow-hidden rounded-md border border-line bg-sunken">
      {image.src && !failed ? (
        <>
          <img
            alt={image.caption}
            className="absolute inset-0 size-full object-contain"
            decoding="async"
            loading="lazy"
            onError={() => setFailed(true)}
            src={image.src}
          />
          <Button
            aria-label="Full size"
            className="absolute inset-0 h-full w-full items-end justify-end rounded-md p-2 focus-visible:shadow-focus-inset hover:bg-transparent"
            onClick={onOpen}
            type="button"
            variant="quiet"
          >
            <span className="inline-flex items-center gap-1 rounded-sm bg-canvas/90 px-2 py-1 text-micro text-fg">
              <Maximize2 aria-hidden="true" className="size-3" /> Full size
            </span>
          </Button>
        </>
      ) : (
        <div className="flex flex-col items-center gap-2 text-meta text-muted-foreground">
          <ImageIcon aria-hidden="true" className="size-5" />
          {image.src ? "Failed to load" : "Unavailable"}
          {image.src ? (
            <Button
              onClick={() => {
                setFailed(false);
                onRetry();
              }}
              size="xs"
              type="button"
              variant="secondary"
            >
              Retry preview
            </Button>
          ) : null}
          {image.originalSrc ? (
            <Button onClick={onOpen} size="xs" type="button" variant="quiet">
              Full size
            </Button>
          ) : null}
        </div>
      )}
    </div>
  );
}

function SeriesRail({
  blockId,
  series,
  images,
  onRetry,
}: {
  blockId?: string;
  series: PanelMediaSeries;
  images: readonly StripImage[];
  onRetry: (image: StripImage) => void;
}) {
  // Only the UI primitives use offsets. A frame can move a capture without changing its ID.
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [pair, setPair] = useState<[string, string] | null>(null);
  const [viewerId, setViewerId] = useState<string | null>(null);
  const selectedIndex = images.findIndex(image => image.id === selectedId);
  const viewerIndex = images.findIndex(image => image.id === viewerId);
  const beforeIndex = images.findIndex(image => image.id === pair?.[0]);
  const afterIndex = images.findIndex(image => image.id === pair?.[1]);
  const safeSelected = selectedIndex < 0 ? images.length - 1 : selectedIndex;
  const canCompare = images.length >= 2;
  const isComparing = beforeIndex >= 0 && afterIndex >= 0;

  // Discard departed IDs so returning to an earlier page never revives a dialog or a pair.
  if (selectedId !== null && selectedIndex < 0) setSelectedId(null);
  if (viewerId !== null && viewerIndex < 0) setViewerId(null);
  if (pair && !isComparing) setPair(null);

  const onOpen = (index: number) => setViewerId(images[index]?.id ?? null);
  const choosePair = (before: number, after: number) => {
    const left = images[before];
    const right = images[after];
    if (left && right && left.id !== right.id) setPair([left.id, right.id]);
  };
  const selectCapture = (index: number) => {
    setSelectedId(images[index]?.id ?? null);
    if (isComparing && index !== beforeIndex && index !== afterIndex) {
      choosePair(beforeIndex, index);
    }
  };
  const current = images[safeSelected];
  const stripItems: MediaStripItem[] = images.map((image, index) => ({
    id: image.id,
    src: image.src ?? undefined,
    // The tile button carries the caption. Only the stage names the displayed image.
    alt: "",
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
      className="@container/capture flex min-w-0 flex-col gap-3 border-t border-line-soft pt-5 first:border-t-0 first:pt-0"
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
                setSelectedId(current?.id ?? null);
                if (isComparing) setPair(null);
                else choosePair(...comparePair(safeSelected, images.length));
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

      <div
        className={cn(
          "grid min-w-0 grid-cols-1 items-start gap-3",
          !isComparing &&
            "@min-[31rem]/capture:grid-cols-[minmax(0,1.85fr)_minmax(0,1fr)] @min-[31rem]/capture:gap-4"
        )}
      >
        {current && !isComparing ? (
          <CapturePreview
            key={current.src ?? current.id}
            image={current}
            onOpen={() => onOpen(safeSelected)}
            onRetry={() => onRetry(current)}
          />
        ) : null}

        <div className="flex min-w-0 flex-col gap-3">
          {current ? (
            <div className="flex min-w-0 flex-col gap-1.5">
              {!isComparing ? (
                <span
                  className="line-clamp-3 text-body leading-relaxed text-fg [overflow-wrap:anywhere]"
                  title={current.caption}
                >
                  {current.caption}
                </span>
              ) : null}
              <div className="flex min-w-0 items-center gap-2 text-meta text-muted-foreground">
                <CaptureMeta media={current.media} />
                {current.media.ref ? (
                  <RefButton blockId={blockId} refValue={current.media.ref} />
                ) : null}
                {isComparing ? (
                  <Button
                    className="ml-auto"
                    onClick={() => onOpen(safeSelected)}
                    size="xs"
                    type="button"
                    variant="quiet"
                  >
                    <Maximize2 aria-hidden="true" className="size-3" /> Full size
                  </Button>
                ) : null}
              </div>
            </div>
          ) : null}
          {canCompare ? (
            <MediaStrip
              ariaLabel={`${series.title} images`}
              items={stripItems}
              onActivateItem={onOpen}
              onRetryItem={item => {
                const image = images.find(entry => entry.id === item.id);
                if (image) onRetry(image);
              }}
              onSelectIndex={selectCapture}
              pairedIndex={
                isComparing ? (safeSelected === beforeIndex ? afterIndex : beforeIndex) : null
              }
              selectedIndex={safeSelected}
            />
          ) : null}
        </div>
      </div>

      {isComparing ? (
        <div className="flex min-w-0 flex-col gap-2">
          <div className="flex items-center gap-1.5">
            <CapturePicker
              images={images}
              label="Before"
              onSelect={index => {
                setSelectedId(images[index]?.id ?? null);
                choosePair(index, afterIndex);
              }}
              other={afterIndex}
              selected={beforeIndex}
            />
            <Button
              aria-label="Swap before and after captures"
              onClick={() => choosePair(afterIndex, beforeIndex)}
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
                setSelectedId(images[index]?.id ?? null);
                choosePair(beforeIndex, index);
              }}
              other={beforeIndex}
              selected={afterIndex}
            />
          </div>
          <ImageCompare
            after={compareSide(images[afterIndex], "After")}
            ariaLabel={`Compare ${series.title}`}
            before={compareSide(images[beforeIndex], "Before")}
            key={JSON.stringify(pair)}
          />
        </div>
      ) : null}
      {viewerIndex >= 0 ? (
        <PanelMediaViewer
          index={viewerIndex}
          items={images.map(image => ({ ...image, src: image.originalSrc }))}
          onIndexChange={onOpen}
          onOpenChange={open => {
            if (!open) setViewerId(null);
          }}
          onRetry={onRetry}
          open
          renderActions={image =>
            image.media.ref ? <RefButton blockId={blockId} refValue={image.media.ref} /> : null
          }
          renderDescription={image => <CaptureMeta media={image.media} />}
          title={series.title}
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
  const series = (block.series ?? []).filter(entry => entry.items.length > 0);

  const imagesOf = (entry: PanelMediaSeries): StripImage[] => {
    const occurrences = new Map<string, number>();
    return entry.items.map((media, index) => {
      const original = entry.originals?.[index] ?? media.asset;
      // A message can attach several originals and a program can reuse an asset.
      const identity = JSON.stringify([entry.id, original, media.ref, media.time]);
      const ordinal = occurrences.get(identity) ?? 0;
      occurrences.set(identity, ordinal + 1);
      const id = `${identity}:${ordinal}`;
      return {
        id,
        media,
        caption: media.caption || media.meta || `Image ${index + 1}`,
        src: assetUrl?.(media.asset, attempts[id] ?? 0) ?? null,
        originalSrc: assetUrl?.(original, attempts[id] ?? 0) ?? null,
      };
    });
  };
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

  return (
    <div className="flex min-w-0 flex-col gap-5" data-slot="panel-media-strip-block">
      {series.map(entry => (
        <SeriesRail
          blockId={block.id}
          images={imagesOf(entry)}
          key={entry.id}
          onRetry={retry}
          series={entry}
        />
      ))}
    </div>
  );
}
