"use client";

import * as content from "@compozy/i18n/messages/ui_content";
import * as controls from "@compozy/i18n/messages/ui_controls";
import { useLocale } from "@compozy/i18n/react";
import * as React from "react";

import { ZoomIn, ZoomOut } from "../../icons";
import { cn } from "../../lib/utils";
import { Button } from "../button";
import { Kbd } from "../kbd";
import { Tooltip, TooltipContent, TooltipTrigger } from "../tooltip";
import { useImageZoom } from "./hooks/use-image-zoom";
import { imageDataUrl } from "./image-data-url";

export interface FileImagePreviewProps extends Omit<React.ComponentProps<"figure">, "children"> {
  /** Base64 image bytes; ignored when `src` is set. */
  data?: string;
  /** png, jpeg, gif, webp, or svg+xml; anything else renders `fallback`. Ignored when `src` is set. */
  mimeType?: string;
  /** Same-origin URL of the image, for files too large to inline as `data`. */
  src?: string;
  alt: string;
  /** Rendered when the type is not previewable or the payload is invalid. */
  fallback?: React.ReactNode;
  /** Follows the dimensions in the caption, such as the file size (`1280 × 720 · 245 KB`). */
  meta?: React.ReactNode;
}

interface ImageSize {
  width: number;
  height: number;
}

/** From this scale up, pixels stay sharp squares instead of a blur. */
const PIXELATED_FROM = 2;
/** The grid that shows through transparent pixels; it sits on the image box only. */
const TRANSPARENCY_GRID =
  "bg-[repeating-conic-gradient(var(--color-line-soft)_0_25%,transparent_0_50%)] bg-[length:16px_16px]";

/**
 * Image preview that never inlines SVG markup, captioned with its dimensions. A large image
 * opens fitted to the pane; 100 %, zoom steps, Cmd/Ctrl+wheel and drag inspect its pixels.
 */
function FileImagePreview({
  data = "",
  mimeType = "",
  src: url,
  fallback = null,
  ...props
}: FileImagePreviewProps) {
  const src = url ?? imageDataUrl(mimeType, data);
  const [failed, setFailed] = React.useState<string | null>(null);
  if (!src || failed === src) return fallback;
  return <ImageStage src={src} onLoadFailed={() => setFailed(src)} {...props} />;
}

function ImageStage({
  src,
  alt,
  meta,
  onLoadFailed,
  className,
  ...props
}: Omit<FileImagePreviewProps, "data" | "mimeType" | "src" | "fallback"> & {
  src: string;
  onLoadFailed: () => void;
}) {
  const locale = useLocale();
  const view = useImageZoom();
  const { zoom, viewportRef, imageRef, viewportHandlers } = view;
  // Dimensions come from the decoded image, so they are known only once it loads. The browser keeps
  // the old image on screen until a new `src` decodes, and its size stays with it.
  const [size, setSize] = React.useState<ImageSize | null>(null);
  const caption = [size ? `${size.width} × ${size.height}` : null, meta].filter(
    part => part !== null && part !== undefined && part !== ""
  );
  const scaled =
    zoom !== "fit" && size
      ? {
          width: size.width * zoom,
          height: size.height * zoom,
          imageRendering: zoom >= PIXELATED_FROM ? ("pixelated" as const) : undefined,
        }
      : null;
  return (
    <figure
      data-slot="file-image-preview"
      data-zoom={zoom}
      className={cn("flex min-h-0 flex-1 flex-col bg-sunken", className)}
      {...props}
    >
      <div className="group/stage relative flex min-h-0 flex-1 flex-col">
        <div
          ref={viewportRef}
          role="region"
          aria-label={content.ui_content_image_viewer({ name: alt }, { locale })}
          aria-description={controls.ui_controls_use_arrow_keys_to_pan_plus_or_minus(
            {},
            { locale }
          )}
          tabIndex={0}
          data-slot="file-image-preview-viewport"
          className={cn(
            "relative flex min-h-0 flex-1 overflow-auto outline-none focus-visible:shadow-focus-inset",
            scaled && "cursor-grab active:cursor-grabbing"
          )}
          {...viewportHandlers}
        >
          <div
            className={cn(
              scaled ? "m-auto shrink-0 p-6" : "absolute inset-6 flex items-center justify-center"
            )}
          >
            <img
              ref={imageRef}
              src={src}
              alt={alt}
              draggable={false}
              onLoad={event => {
                const image = event.currentTarget;
                if (image.naturalWidth > 0 && image.naturalHeight > 0) {
                  setSize({ width: image.naturalWidth, height: image.naturalHeight });
                }
              }}
              onError={onLoadFailed}
              style={scaled ?? undefined}
              className={cn(
                "block rounded-xs outline-1 -outline-offset-1 outline-line select-none",
                TRANSPARENCY_GRID,
                scaled ? "max-w-none" : "max-h-full max-w-full object-contain"
              )}
            />
          </div>
        </div>
        {size ? <ImageZoomControls view={view} /> : null}
      </div>
      {/* The row keeps its height while the image decodes, so the stage never moves. */}
      <figcaption
        data-slot="file-image-preview-caption"
        className="min-h-8 shrink-0 truncate px-3 pt-1 pb-2 text-center text-xs text-muted-foreground tabular-nums"
      >
        {caption.map((part, index) => (
          <React.Fragment key={index}>
            {index > 0 ? " · " : null}
            {part}
          </React.Fragment>
        ))}
      </figcaption>
    </figure>
  );
}

function ZoomStep({
  label,
  shortcut,
  children,
  ...props
}: Pick<React.ComponentProps<typeof Button>, "disabled" | "onClick"> & {
  label: string;
  shortcut: string;
  children: React.ReactNode;
}) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            type="button"
            variant="quiet"
            size="icon-xs"
            aria-label={label}
            className="[&_svg:not([class*='size-'])]:size-3.5"
            {...props}
          />
        }
      >
        {children}
      </TooltipTrigger>
      <TooltipContent>
        {label} <Kbd>{shortcut}</Kbd>
      </TooltipContent>
    </Tooltip>
  );
}

/** Floats over the stage: on hover, on keyboard focus, and always for a coarse pointer. */
function ImageZoomControls({ view }: { view: ReturnType<typeof useImageZoom> }) {
  const locale = useLocale();
  const { zoom, scale } = view;
  const percent = (value: number) => value.toLocaleString(locale, { style: "percent" });
  return (
    <div className="pointer-events-none absolute inset-x-2 bottom-3 flex justify-center">
      <div
        role="group"
        aria-label={controls.ui_controls_zoom({}, { locale })}
        data-slot="file-image-preview-zoom"
        className="pointer-events-auto flex max-w-full items-center gap-0.5 rounded-pill bg-popover p-1 opacity-0 shadow-pop transition-opacity duration-base ease-out group-hover/stage:opacity-100 group-has-[:focus-visible]/stage:opacity-100 motion-reduce:transition-none pointer-coarse:opacity-100"
      >
        <ZoomStep
          label={controls.ui_controls_zoom_out({}, { locale })}
          shortcut="-"
          disabled={view.atMin}
          onClick={view.zoomOut}
        >
          <ZoomOut aria-hidden />
        </ZoomStep>
        <output className="min-w-11 text-center text-xs text-fg-2 tabular-nums">
          {scale === null ? null : percent(scale)}
        </output>
        <ZoomStep
          label={controls.ui_controls_zoom_in({}, { locale })}
          shortcut="+"
          disabled={view.atMax}
          onClick={view.zoomIn}
        >
          <ZoomIn aria-hidden />
        </ZoomStep>
        <span aria-hidden className="mx-0.5 h-4 w-px shrink-0 bg-line" />
        <Button
          type="button"
          variant="ghost"
          size="xs"
          className="text-muted-foreground hover:text-fg"
          aria-pressed={zoom === "fit"}
          onClick={() => view.zoomTo("fit")}
        >
          {content.ui_content_image_fit({}, { locale })}
        </Button>
        <Button
          type="button"
          variant="ghost"
          size="xs"
          className="text-muted-foreground hover:text-fg"
          aria-pressed={zoom === 1}
          onClick={() => view.zoomTo(1)}
        >
          {percent(1)}
        </Button>
      </div>
    </div>
  );
}

export { FileImagePreview };
