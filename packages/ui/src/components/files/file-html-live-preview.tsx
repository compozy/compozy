"use client";

import * as React from "react";

import { cn } from "../../lib/utils";
import { useElementWidth } from "./hooks/use-element-width";
import { useFrameStage } from "./hooks/use-frame-stage";
import { useHtmlLiveEvents } from "./hooks/use-html-live-events";
import { useHtmlLiveFrames } from "./hooks/use-html-live-frames";

/**
 * What the page may do. `allow-same-origin` must never join this list: with it the page's scripts
 * would act as the app, with the app's credentials. `allow-popups` must not join it either: the
 * desktop app opens each popup in the operator's browser, also one that no click asked for.
 */
const LIVE_SANDBOX = "allow-scripts allow-forms allow-modals allow-downloads";

export interface FileHtmlLivePreviewState {
  /** A page is on its way, whether or not an older one is still on screen. */
  loading: boolean;
  /** Below 1, the page is drawn smaller so that `pageWidth` fits the stage. */
  scale: number;
}

export interface FileHtmlLivePreviewProps extends Omit<
  React.ComponentProps<"div">,
  "children" | "title"
> {
  /** URL of the page. It must be isolated by its server too (a CSP `sandbox`). */
  src: string;
  /** Accessible name of the frame, such as the file name. */
  title: string;
  /** A new value loads the page again behind the old one, which stays until the new one is ready. */
  version?: string | number;
  /** A new value drops the page at once and loads it again. */
  reload?: number;
  /** Layout width of the page in CSS pixels, centered on the stage; the stage's width without it. */
  pageWidth?: number;
  /**
   * The frame on screen loaded again on its own: the page navigated, or its element moved. When
   * `blocked`, the page went to a URL that the app does not allow, and an error page replaced it.
   */
  onRevisit?: (blocked: boolean) => void;
  /**
   * The page on screen asks to open `href` outside the frame. A script can ask this without a
   * click, so check the URL and the user activation.
   */
  onOpenLink?: (href: string) => void;
  /** The bar above the stage. */
  toolbar?: (state: FileHtmlLivePreviewState) => React.ReactNode;
}

/**
 * An HTML page that runs, isolated from the app: its scripts and forms work in an opaque
 * origin that cannot read the app's storage, cookies or API. For markup that must not run, use
 * `FileHtmlPreview`.
 */
function FileHtmlLivePreview({
  src,
  title,
  version = "",
  reload = 0,
  pageWidth,
  onRevisit,
  onOpenLink,
  toolbar,
  className,
  ...props
}: FileHtmlLivePreviewProps) {
  const stageRef = React.useRef<HTMLDivElement | null>(null);
  const [areaRef, areaWidth] = useElementWidth();
  const loadIsBlocked = useHtmlLiveEvents(stageRef, onOpenLink);
  const { frames, shownId, loading, onFrameLoad } = useHtmlLiveFrames(
    stageRef,
    { src, version, reload },
    () => onRevisit?.(loadIsBlocked())
  );
  useFrameStage(stageRef);
  const scale = pageWidth && areaWidth > 0 ? Math.min(1, areaWidth / pageWidth) : 1;
  return (
    <div
      data-slot="file-html-live-preview"
      data-page-width={pageWidth ?? "fit"}
      aria-busy={loading}
      className={cn("@container/html-stage flex min-h-0 min-w-0 flex-1 flex-col", className)}
      {...props}
    >
      {toolbar?.({ loading, scale })}
      <div
        ref={stageRef}
        data-slot="file-html-live-preview-stage"
        className="group/stage flex min-h-0 flex-1 bg-sunken p-2 @md/html-stage:p-3"
      >
        <div ref={areaRef} className="flex min-w-0 flex-1 justify-center">
          <div
            className="relative h-full shrink-0 overflow-hidden rounded-sm bg-white ring-1 ring-line"
            style={{ width: pageWidth ? pageWidth * scale : "100%" }}
          >
            {frames.map(frame => {
              const waiting = frame.id !== shownId;
              return (
                <iframe
                  key={frame.id}
                  data-slot="file-html-live-preview-frame"
                  title={title}
                  sandbox={LIVE_SANDBOX}
                  referrerPolicy="no-referrer"
                  src={frame.src}
                  inert={waiting}
                  aria-hidden={waiting || undefined}
                  onLoad={() => onFrameLoad(frame)}
                  className={cn(
                    "absolute top-0 left-0 origin-top-left border-0 bg-white group-data-shielded/stage:pointer-events-none",
                    waiting && "invisible"
                  )}
                  style={{
                    width: pageWidth ?? "100%",
                    height: `${100 / scale}%`,
                    transform: scale < 1 ? `scale(${scale})` : undefined,
                  }}
                />
              );
            })}
          </div>
        </div>
      </div>
    </div>
  );
}

export { FileHtmlLivePreview };
