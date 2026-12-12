import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  ImageCompare,
  type ImageCompareSide,
} from "@compozy/ui";
import { ArrowRightLeft, ChevronDown } from "@compozy/ui/icons";

import type { PanelBlock, PanelMedia } from "../../types";
import { usePanelBlockHost } from "../../hooks/use-panel-block-host";
import type { StripImage } from "./media-strip-block";
import { PanelClockTime } from "./panel-clock-time";

/**
 * `compare`: two images of extension storage overlaid with a divider that moves by pointer and by
 * keyboard (US-024 AC-2, US-034). A refused reference or a failed load shows the failure plate of
 * its side.
 */
export function CompareBlock({ block }: { block: PanelBlock }) {
  const { assetUrl } = usePanelBlockHost();
  const side = (media: PanelMedia | null | undefined, label: string): ImageCompareSide => {
    const src = assetUrl?.(media?.asset) ?? null;
    return {
      src: src ?? "",
      alt: media?.caption || label,
      label,
      caption: media?.caption,
      timestamp: media?.time,
      state: src ? "ready" : "error",
    };
  };
  return (
    <div className="min-w-0" data-slot="panel-compare-block">
      <ImageCompare
        after={side(block.after, "After")}
        ariaLabel="Compare before and after"
        before={side(block.before, "Before")}
      />
    </div>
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

/** Pair controls and originals share the same identity across pagination. */
export function CaptureComparison({
  images,
  title,
  beforeIndex,
  afterIndex,
  choosePair,
  onSelect,
}: {
  images: readonly StripImage[];
  title: string;
  beforeIndex: number;
  afterIndex: number;
  choosePair: (before: number, after: number) => void;
  onSelect: (index: number) => void;
}) {
  return (
    <div className="flex min-w-0 flex-col gap-2">
      <div className="flex items-center gap-1.5">
        <CapturePicker
          images={images}
          label="Before"
          onSelect={index => {
            onSelect(index);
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
            onSelect(index);
            choosePair(beforeIndex, index);
          }}
          other={beforeIndex}
          selected={afterIndex}
        />
      </div>
      <ImageCompare
        after={compareSide(images[afterIndex], "After")}
        ariaLabel={`Compare ${title}`}
        key={JSON.stringify([images[beforeIndex]?.id, images[afterIndex]?.id])}
        before={compareSide(images[beforeIndex], "Before")}
      />
    </div>
  );
}
