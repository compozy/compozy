/**
 * Full-panel-width (16:10) large preview rendered beneath the filmstrip for the single
 * open series in S11 Progress. Clicking a ready preview opens the full-size viewer dialog;
 * failed/loading states show the hatched Worqio-ported canvas with an inline Retry action.
 */
import { AlertCircle, CircleOff, ImageIcon, RefreshCw } from "@compozy/ui/icons";

import { Button } from "@compozy/ui";

import type { SwarmCapture } from "../model";
import { MEDIA_HATCH_STYLE, type MediaStripItemState } from "./media-strip-model";

export interface ProgressCapturePreviewProps {
  capture: SwarmCapture;
  state: MediaStripItemState;
  onOpenViewer: () => void;
  onRetry: () => void;
}

export function ProgressCapturePreview({
  capture,
  state,
  onOpenViewer,
  onRetry,
}: ProgressCapturePreviewProps) {
  if (state === "loading") {
    return (
      <div
        aria-busy="true"
        className="flex h-[clamp(164px,26vh,276px)] w-full flex-col items-center justify-center gap-2 rounded-md border border-line bg-sunken p-4 text-subtle"
        data-slot="progress-capture-preview"
        data-state="loading"
        style={MEDIA_HATCH_STYLE}
      >
        <ImageIcon
          aria-hidden="true"
          className="size-5 motion-safe:animate-pulse motion-reduce:animate-none"
        />
        <span className="text-micro text-muted-foreground">Reloading capture…</span>
      </div>
    );
  }

  if (state === "error") {
    return (
      <div
        className="flex h-[clamp(164px,26vh,276px)] w-full flex-col items-center justify-center gap-2 rounded-md border border-line bg-sunken p-3 text-center"
        data-slot="progress-capture-preview"
        data-state="error"
        data-testid={`capture-preview-failed-${capture.id}`}
        style={MEDIA_HATCH_STYLE}
      >
        <AlertCircle aria-hidden="true" className="size-5 text-destructive" />
        <div className="flex max-w-sm flex-col gap-0.5">
          <p className="m-0 text-small-body font-medium text-fg-strong">
            Couldn&apos;t load this capture
          </p>
          <p className="m-0 text-micro leading-snug text-muted-foreground">{capture.caption}</p>
        </div>
        <Button
          data-testid={`capture-preview-retry-${capture.id}`}
          onClick={onRetry}
          size="xs"
          type="button"
          variant="secondary"
        >
          <RefreshCw aria-hidden="true" className="size-3" />
          Retry
        </Button>
      </div>
    );
  }

  if (state === "unavailable" || !capture.src) {
    return (
      <div
        className="flex h-[clamp(164px,26vh,276px)] w-full flex-col items-center justify-center gap-1.5 rounded-md border border-line bg-sunken p-4 text-subtle"
        data-slot="progress-capture-preview"
        data-state="unavailable"
        style={MEDIA_HATCH_STYLE}
      >
        <CircleOff aria-hidden="true" className="size-5" />
        <span className="text-micro text-muted-foreground">Capture unavailable</span>
      </div>
    );
  }

  return (
    <button
      aria-label={`Open full-size viewer for ${capture.caption}`}
      className="group/preview relative flex h-[clamp(164px,26vh,276px)] w-full items-center justify-center overflow-hidden rounded-md border border-line bg-sunken text-left outline-none transition-[border-color,box-shadow] duration-fast ease-out hover:border-line-strong focus-visible:shadow-focus-ring"
      data-slot="progress-capture-preview"
      data-state="ready"
      data-testid={`capture-preview-${capture.id}`}
      onClick={onOpenViewer}
      type="button"
    >
      <img
        alt={capture.caption}
        className="block size-full object-contain"
        decoding="async"
        height={capture.height}
        src={capture.src}
        width={capture.width}
      />
    </button>
  );
}
