/**
 * Full-size capture viewer dialog for S11 Progress (`US-024 AC-3`, `AC-4`).
 * Takes ~90% of window width and height so the capture fills the dialog contained,
 * showing one size value from the fixture, Previous/Next buttons + arrow keys,
 * failed-image Retry, message jump links, and switching straight into Compare mode.
 */
import {
  AlertCircle,
  ArrowLeft,
  ArrowRight,
  Columns2,
  ImageIcon,
  MessageSquare,
  RefreshCw,
} from "@compozy/ui/icons";
import { useState } from "react";

import {
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";

import { AgentAvatar } from "../../always-on-agents-shared/agent-avatar";
import type { SwarmCapture, SwarmCaptureSeries } from "../model";
import { FeedClockTime } from "../swarm-time";
import { useMediaViewerKeys } from "./hooks/use-media-viewer-keys";
import {
  MEDIA_HATCH_STYLE,
  formatMediaDimensions,
  type MediaStripItemState,
} from "./media-strip-model";

export interface MediaViewerDialogProps {
  open: boolean;
  series: SwarmCaptureSeries | null;
  captureIndex: number;
  captureState: MediaStripItemState;
  onOpenChange: (open: boolean) => void;
  onSelectIndex: (nextIndex: number) => void;
  onRetryCapture: (capture: SwarmCapture) => void;
  onCompareCapture?: (series: SwarmCaptureSeries, captureIndex: number) => void;
  onJumpToMessage?: (seq: number) => void;
  onSelectMember?: (memberName: string) => void;
}

function ViewerFallbackStage({
  state,
  caption,
  onRetry,
}: {
  state: MediaStripItemState;
  caption: string;
  onRetry: () => void;
}) {
  if (state === "loading") {
    return (
      <div
        aria-busy="true"
        className="flex size-full flex-col items-center justify-center gap-2 bg-sunken p-8 text-subtle"
        style={MEDIA_HATCH_STYLE}
      >
        <ImageIcon
          aria-hidden="true"
          className="size-6 motion-safe:animate-pulse motion-reduce:animate-none"
        />
        <span className="text-small-body text-muted-foreground">Loading capture…</span>
      </div>
    );
  }

  return (
    <div
      className="flex size-full flex-col items-center justify-center gap-3 bg-sunken p-8 text-center"
      data-testid="media-viewer-failed"
      style={MEDIA_HATCH_STYLE}
    >
      <AlertCircle aria-hidden="true" className="size-6 text-destructive" />
      <div className="flex max-w-md flex-col gap-1">
        <p className="m-0 text-item-title font-medium text-fg-strong">
          Couldn&apos;t load this capture
        </p>
        <p className="m-0 text-small-body text-muted-foreground">{caption}</p>
      </div>
      <Button onClick={onRetry} size="sm" type="button" variant="secondary">
        <RefreshCw aria-hidden="true" className="size-3.5" />
        Retry
      </Button>
    </div>
  );
}

export function MediaViewerDialog({
  open,
  series,
  captureIndex,
  captureState,
  onOpenChange,
  onSelectIndex,
  onRetryCapture,
  onCompareCapture,
  onJumpToMessage,
  onSelectMember,
}: MediaViewerDialogProps) {
  const [failedSrc, setFailedSrc] = useState<string | null>(null);
  const total = series?.captures.length ?? 0;
  const safeIndex = total > 0 ? Math.max(0, Math.min(captureIndex, total - 1)) : 0;
  const capture = series?.captures[safeIndex] ?? null;
  const hasPrev = safeIndex > 0;
  const hasNext = safeIndex < total - 1;

  useMediaViewerKeys({
    open: open && capture !== null,
    index: safeIndex,
    total,
    onSelectIndex,
  });

  if (!series || !capture) return null;

  const effectiveState: MediaStripItemState =
    captureState === "ready" && failedSrc === capture.src ? "error" : captureState;
  const dimLabel = formatMediaDimensions(capture.width, capture.height);
  const compareLabel = safeIndex > 0 ? "Compare with previous" : "Compare with next";

  return (
    <Dialog onOpenChange={onOpenChange} open={open}>
      <DialogContent
        className="flex h-[90vh] max-h-[90vh] w-[90vw] max-w-[90vw] flex-col sm:max-w-[90vw]"
        data-testid="media-viewer-dialog"
        style={{ maxHeight: "90vh" }}
        unframed
      >
        <DialogHeader className="gap-1.5 pr-12" variant="ruled">
          <div className="flex items-baseline gap-2">
            <DialogTitle className="min-w-0 leading-snug">{capture.caption}</DialogTitle>
            <span className="shrink-0 text-micro text-subtle tabular-nums">
              {safeIndex + 1} of {total}
            </span>
          </div>
          <DialogDescription className="flex flex-wrap items-center gap-x-2 gap-y-1 text-micro text-muted-foreground">
            <span className="font-medium text-fg-2">{series.title}</span>
            <span aria-hidden="true" className="text-subtle">
              ·
            </span>
            <Tooltip>
              <TooltipTrigger
                render={
                  <button
                    className="inline-flex max-w-44 items-center gap-1.5 rounded-xs text-fg-2 outline-none hover:text-fg-strong hover:underline focus-visible:shadow-focus-ring"
                    onClick={() => onSelectMember?.(capture.author)}
                    type="button"
                  />
                }
              >
                <AgentAvatar
                  appearance={{ avatar: "generated", seed: capture.author }}
                  label={capture.author}
                  quietIdle
                  size={16}
                  still
                />
                <span className="truncate">{capture.author}</span>
              </TooltipTrigger>
              <TooltipContent>{capture.author}</TooltipContent>
            </Tooltip>
            <span aria-hidden="true" className="text-subtle">
              ·
            </span>
            <FeedClockTime className="text-micro text-muted-foreground" iso={capture.takenAt} />
            {dimLabel ? (
              <>
                <span aria-hidden="true" className="text-subtle">
                  ·
                </span>
                <span className="tabular-nums">{dimLabel}</span>
              </>
            ) : null}
          </DialogDescription>
        </DialogHeader>

        <div className="flex min-h-0 flex-1 items-center justify-center overflow-hidden bg-sunken p-4">
          {effectiveState === "ready" ? (
            <img
              alt={capture.caption}
              className="block size-full object-contain"
              data-testid="media-viewer-image"
              decoding="async"
              height={capture.height}
              onError={() => setFailedSrc(capture.src)}
              src={capture.src}
              width={capture.width}
            />
          ) : (
            <ViewerFallbackStage
              caption={capture.caption}
              onRetry={() => {
                setFailedSrc(null);
                onRetryCapture(capture);
              }}
              state={effectiveState}
            />
          )}
        </div>

        <DialogFooter className="items-center justify-between sm:justify-between" variant="ruled">
          <div className="flex flex-wrap items-center gap-1.5">
            {total >= 2 && onCompareCapture ? (
              <Button
                data-testid="media-viewer-compare"
                onClick={() => onCompareCapture(series, safeIndex)}
                size="sm"
                type="button"
                variant="secondary"
              >
                <Columns2 aria-hidden="true" className="size-3.5" />
                {compareLabel}
              </Button>
            ) : null}
            {onJumpToMessage ? (
              <Button
                data-testid="media-viewer-message-link"
                onClick={() => onJumpToMessage(capture.messageSeq)}
                size="sm"
                type="button"
                variant="quiet"
              >
                <MessageSquare aria-hidden="true" className="size-3.5" />
                <span>
                  Message <span className="font-mono text-mono-id">#{capture.messageSeq}</span>
                </span>
              </Button>
            ) : null}
          </div>

          <div className="flex items-center gap-1.5">
            <Button
              aria-keyshortcuts="ArrowLeft"
              data-testid="media-viewer-prev"
              disabled={!hasPrev}
              onClick={() => onSelectIndex(safeIndex - 1)}
              size="sm"
              type="button"
              variant="secondary"
            >
              <ArrowLeft aria-hidden="true" className="size-3.5" />
              Previous
            </Button>
            <Button
              aria-keyshortcuts="ArrowRight"
              data-testid="media-viewer-next"
              disabled={!hasNext}
              onClick={() => onSelectIndex(safeIndex + 1)}
              size="sm"
              type="button"
              variant="secondary"
            >
              Next
              <ArrowRight aria-hidden="true" className="size-3.5" />
            </Button>
          </div>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
