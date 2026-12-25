import * as m from "@compozy/i18n/messages/composer";
import { useLocale } from "@compozy/i18n/react";
import { useState, type ComponentProps } from "react";

import { Button } from "@compozy/ui";

import { cn } from "@/lib/utils";
import { sessionAttachmentImageSize } from "../lib/session-attachment-geometry";

import { SessionAttachmentImagePreview } from "./session-attachment-image-preview";

export interface SessionAttachmentFrameProps extends ComponentProps<"button"> {
  filename: string;
  src: string;
  width?: number;
  height?: number;
}

/** What happened to the image of one address. `refocus` keeps the focus in the frame when it swaps. */
type ImageLoad =
  | { src: string; status: "failed" | "retrying"; refocus: boolean }
  | { src: string; status: "loaded"; width: number; height: number };

function focusOnMount(node: HTMLElement | null): void {
  node?.focus({ preventScroll: true });
}

/** Takes the place of an image that did not load, at the size of its frame. */
function FailedAttachmentFrame({
  filename,
  width,
  height,
  refocus,
  onRetry,
}: Pick<SessionAttachmentFrameProps, "filename" | "width" | "height"> & {
  refocus: boolean;
  onRetry: () => void;
}) {
  const locale = useLocale();
  return (
    <div
      data-testid="user-message-attachment-failed"
      title={filename}
      style={sessionAttachmentImageSize(width, height)}
      className="flex min-h-24 min-w-44 flex-col items-center justify-center gap-1 rounded-lg bg-surface-2 px-3 text-center"
    >
      <span className="w-full truncate text-small-body font-medium text-fg">{filename}</span>
      <span className="text-micro text-muted-foreground">
        {m.composer_couldnt_load_the_image({}, { locale })}
      </span>
      <Button
        ref={refocus ? focusOnMount : undefined}
        type="button"
        variant="ghost"
        size="xs"
        aria-label={m.composer_retry_loading_filename({ filename }, { locale })}
        onClick={onRetry}
      >
        {m.composer_retry({}, { locale })}
      </Button>
    </div>
  );
}

/** Renders a transcript image as a preview button that preserves the session route. */
export function SessionAttachmentFrame({
  filename,
  src,
  className,
  title,
  width,
  height,
  ...props
}: SessionAttachmentFrameProps) {
  const locale = useLocale();
  const [lastLoad, setLastLoad] = useState<ImageLoad | null>(null);
  const load = lastLoad?.src === src ? lastLoad : null;

  if (load?.status === "failed") {
    return (
      <FailedAttachmentFrame
        filename={filename}
        width={width}
        height={height}
        refocus={load.refocus}
        onRetry={() => setLastLoad({ src, status: "retrying", refocus: true })}
      />
    );
  }

  const hasSize = width && height && width > 0 && height > 0;
  const box =
    !hasSize && load?.status === "loaded"
      ? sessionAttachmentImageSize(load.width, load.height)
      : sessionAttachmentImageSize(width, height);

  return (
    <SessionAttachmentImagePreview
      filename={filename}
      source={src}
      trigger={
        <Button
          ref={load?.status === "retrying" && load.refocus ? focusOnMount : undefined}
          type="button"
          variant="ghost"
          aria-label={m.composer_preview_filename({ filename }, { locale })}
          data-testid="user-message-attachment-frame"
          title={title ?? filename}
          className={cn(
            "att-frame group/att-frame relative block h-auto max-w-full shrink-0 overflow-hidden p-0",
            "rounded-lg bg-surface-2",
            "transition-shadow duration-base ease-out hover:shadow-card",
            "focus-visible:shadow-focus-ring focus-visible:outline-none",
            className
          )}
          {...props}
        >
          <img
            src={src}
            alt={filename}
            loading="lazy"
            decoding="async"
            onLoad={event => {
              const { naturalWidth, naturalHeight } = event.currentTarget;
              setLastLoad(
                hasSize
                  ? null
                  : { src, status: "loaded", width: naturalWidth, height: naturalHeight }
              );
            }}
            onError={event =>
              setLastLoad({
                src,
                status: "failed",
                refocus: event.currentTarget.closest(":focus") !== null,
              })
            }
            {...(width && width > 0 ? { width } : {})}
            {...(height && height > 0 ? { height } : {})}
            style={{ width: box.width, aspectRatio: box.width / box.height }}
            className="block h-auto max-w-full object-cover"
          />
          <span
            aria-hidden="true"
            className={cn(
              "pointer-events-none absolute bottom-2 left-2 max-w-[calc(100%-16px)] truncate",
              "rounded-xs bg-canvas/90 px-2 py-1 font-mono text-micro text-muted-foreground",
              "opacity-0 transition-opacity duration-base ease-out pointer-coarse:opacity-100 motion-reduce:transition-none",
              "group-hover/att-frame:opacity-100",
              "group-focus-visible/att-frame:opacity-100"
            )}
          >
            {filename}
          </span>
        </Button>
      }
    />
  );
}
