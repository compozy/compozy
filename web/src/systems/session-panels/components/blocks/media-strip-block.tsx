import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import { Button, cn, Empty, MediaStrip, type MediaStripItem } from "@compozy/ui";
import { ChevronLeft, ChevronRight, Columns2, ImageIcon, Maximize2 } from "@compozy/ui/icons";
import { useState } from "react";

import { usePanelBlockHost } from "../../hooks/use-panel-block-host";
import { usePanelMediaStrip } from "../../hooks/use-panel-media-strip";
import { PANEL_FOCUS_HANDLER, panelFocusArgs } from "../../lib/panel-events";
import { panelRefLabel } from "../../lib/panel-format";
import type { PanelBlock, PanelMedia, PanelMediaSeries } from "../../types";
import { PanelMediaViewer, type PanelMediaViewerItem } from "../panel-media-viewer";
import { CaptureComparison } from "./compare-block";
import { PanelClockTime } from "./panel-clock-time";

export interface StripImage extends PanelMediaViewerItem {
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

function RefButton({ blockId, refValue }: { blockId?: string; refValue: string }) {
  const locale = useLocale();

  const { sendEvent } = usePanelBlockHost();
  if (!sendEvent)
    return <span className="shrink-0 font-mono text-mono-id">{panelRefLabel(refValue)}</span>;
  return (
    <button
      aria-label={m.panels_go_to_value({ value: panelRefLabel(refValue) }, { locale })}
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
  const locale = useLocale();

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
            aria-label={m.panels_full_size({}, { locale })}
            className="absolute inset-0 h-full w-full items-end justify-end rounded-md p-2 focus-visible:shadow-focus-inset hover:bg-transparent"
            onClick={onOpen}
            type="button"
            variant="quiet"
          >
            <span className="inline-flex items-center gap-1 rounded-sm bg-canvas/90 px-2 py-1 text-micro text-fg">
              <Maximize2 aria-hidden="true" className="size-3" />{" "}
              {m.panels_full_size({}, { locale })}
            </span>
          </Button>
        </>
      ) : (
        <div className="flex flex-col items-center gap-2 text-meta text-muted-foreground">
          <ImageIcon aria-hidden="true" className="size-5" />
          {image.src
            ? m.panels_failed_to_load({}, { locale })
            : m.panels_unavailable({}, { locale })}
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
              {m.panels_retry_preview({}, { locale })}
            </Button>
          ) : null}
          {image.originalSrc ? (
            <Button onClick={onOpen} size="xs" type="button" variant="quiet">
              {m.panels_full_size({}, { locale })}
            </Button>
          ) : null}
        </div>
      )}
    </div>
  );
}

function CaptureNavigation({
  selected,
  total,
  isComparing,
  onSelect,
  onToggle,
}: {
  selected: number;
  total: number;
  isComparing: boolean;
  onSelect: (index: number) => void;
  onToggle: () => void;
}) {
  const locale = useLocale();

  return (
    <div className="flex shrink-0 items-center gap-1">
      <Button
        variant="quiet"
        size="icon-xs"
        aria-label={m.panels_previous_capture({}, { locale })}
        disabled={selected === 0}
        onClick={() => onSelect(selected - 1)}
      >
        <ChevronLeft aria-hidden="true" />
      </Button>
      <span className="text-micro text-muted-foreground tabular-nums">
        {selected + 1} / {total}
      </span>
      <Button
        variant="quiet"
        size="icon-xs"
        aria-label={m.panels_next_capture({}, { locale })}
        disabled={selected === total - 1}
        onClick={() => onSelect(selected + 1)}
      >
        <ChevronRight aria-hidden="true" />
      </Button>
      <Button
        aria-pressed={isComparing}
        onClick={onToggle}
        size="xs"
        type="button"
        variant={isComparing ? "secondary" : "quiet"}
      >
        <Columns2 aria-hidden="true" className="size-3" />
        {isComparing ? m.panels_comparing({}, { locale }) : m.panels_compare({}, { locale })}
      </Button>
    </div>
  );
}

function CaptureInfo({
  current,
  blockId,
  isComparing,
  onOpen,
}: {
  current: StripImage;
  blockId?: string;
  isComparing: boolean;
  onOpen: () => void;
}) {
  const locale = useLocale();

  return (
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
        {current.media.ref ? <RefButton blockId={blockId} refValue={current.media.ref} /> : null}
        {isComparing ? (
          <Button className="ms-auto" onClick={onOpen} size="xs" type="button" variant="quiet">
            <Maximize2 aria-hidden="true" className="size-3" /> {m.panels_full_size({}, { locale })}
          </Button>
        ) : null}
      </div>
    </div>
  );
}

function stripItems(
  images: readonly StripImage[],
  before: number,
  after: number,
  locale: Locale = getLocale()
): MediaStripItem[] {
  return images.map((image, index) => ({
    id: image.id,
    src: image.src ?? undefined,
    // The tile button carries the caption. Only the stage names the displayed image.
    alt: "",
    timestamp: image.media.time,
    caption: image.caption,
    state: image.src === null ? "unavailable" : "ready",
    tag:
      index === before
        ? m.panels_before({}, { locale })
        : index === after
          ? m.panels_after({}, { locale })
          : undefined,
  }));
}

function CaptureViewer({
  viewer,
  images,
  blockId,
  onRetry,
  title,
}: {
  viewer: ReturnType<typeof usePanelMediaStrip>["viewer"];
  images: readonly StripImage[];
  blockId?: string;
  onRetry: (image: StripImage) => void;
  title: string;
}) {
  if (viewer.index < 0) return null;
  return (
    <PanelMediaViewer
      index={viewer.index}
      items={images.map(image => ({ ...image, src: image.originalSrc }))}
      onIndexChange={viewer.select}
      onOpenChange={open => {
        if (!open) viewer.clear();
      }}
      onRetry={onRetry}
      open
      renderActions={image =>
        image.media.ref ? <RefButton blockId={blockId} refValue={image.media.ref} /> : null
      }
      renderDescription={image => <CaptureMeta media={image.media} />}
      title={title}
    />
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
  const locale = useLocale();

  const {
    viewer,
    selected,
    setSelected,
    beforeIndex,
    afterIndex,
    choosePair,
    isComparing,
    pairedIndex,
    toggleComparison,
    selectCapture,
  } = usePanelMediaStrip(images);
  const current = images[selected];
  const canCompare = images.length >= 2;
  const countWord =
    images.length === 1 ? m.panels_image({}, { locale }) : m.panels_images({}, { locale });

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
          <CaptureNavigation
            selected={selected}
            total={images.length}
            isComparing={isComparing}
            onSelect={selectCapture}
            onToggle={toggleComparison}
          />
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
            onOpen={() => viewer.select(selected)}
            onRetry={() => onRetry(current)}
          />
        ) : null}

        <div className="flex min-w-0 flex-col gap-3">
          {current ? (
            <CaptureInfo
              current={current}
              blockId={blockId}
              isComparing={isComparing}
              onOpen={() => viewer.select(selected)}
            />
          ) : null}
          {canCompare ? (
            <MediaStrip
              ariaLabel={m.panels_title_images({ title: series.title }, { locale })}
              items={stripItems(images, beforeIndex, afterIndex, locale)}
              onActivateItem={viewer.select}
              onRetryItem={item => {
                const image = images.find(entry => entry.id === item.id);
                if (image) onRetry(image);
              }}
              onSelectIndex={selectCapture}
              pairedIndex={pairedIndex}
              selectedIndex={selected}
            />
          ) : null}
        </div>
      </div>

      {isComparing ? (
        <CaptureComparison
          images={images}
          title={series.title}
          beforeIndex={beforeIndex}
          afterIndex={afterIndex}
          choosePair={choosePair}
          onSelect={setSelected}
        />
      ) : null}
      <CaptureViewer
        viewer={viewer}
        images={images}
        blockId={blockId}
        onRetry={onRetry}
        title={series.title}
      />
    </section>
  );
}

/**
 * `media_strip`: image series from extension storage (US-024, US-034). Each series is a strip,
 * newest last, with a compare toggle from two images on and a full-size viewer. Images load only
 * through the host's asset route; any other reference shows a placeholder.
 */
export function MediaStripBlock({ block }: { block: PanelBlock }) {
  const locale = useLocale();

  const { assetUrl } = usePanelBlockHost();
  const [attempts, setAttempts] = useState<Readonly<Record<string, number>>>({});
  const series = (block.series ?? []).filter(entry => entry.items.length > 0);

  const imagesOf = (entry: PanelMediaSeries): StripImage[] => {
    const occurrences = new Map<string, number>();
    return entry.items.map((media, index) => {
      const original = entry.originals?.[index] ?? media.asset;
      // The same post can attach the same bytes twice with different captions.
      // Use an ordinal only for indistinguishable entries, never for different captures.
      const identity = JSON.stringify([
        entry.id,
        original,
        media.asset,
        media.ref,
        media.time,
        media.caption,
        media.meta,
      ]);
      const ordinal = occurrences.get(identity) ?? 0;
      occurrences.set(identity, ordinal + 1);
      const id = `${identity}:${ordinal}`;
      return {
        id,
        media,
        caption:
          media.caption || media.meta || m.panels_image_value({ value: index + 1 }, { locale }),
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
          title={block.title || m.panels_no_images_yet({}, { locale })}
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
