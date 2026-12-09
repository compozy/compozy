/**
 * Selected capture caption and artifact-to-message metadata foot rendered beneath a
 * series filmstrip (`agent-loop-clean.tsx` artifact-to-step link on flat CompozyOS hairlines).
 */
import { Maximize2, MessageSquare } from "@compozy/ui/icons";

import { Button, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";

import type { SwarmCapture } from "../model";
import { FeedClockTime } from "../swarm-time";
import type { MediaStripItemState } from "./media-strip-model";

export interface ProgressCaptureFootProps {
  capture: SwarmCapture;
  captureIndex: number;
  total: number;
  state: MediaStripItemState;
  onOpenViewer: () => void;
  onJumpToMessage?: (seq: number) => void;
}

export function ProgressCaptureFoot({
  capture,
  captureIndex,
  total,
  state,
  onOpenViewer,
  onJumpToMessage,
}: ProgressCaptureFootProps) {
  return (
    <div
      className="flex flex-wrap items-start justify-between gap-x-3 gap-y-1.5 pt-0.5 text-micro"
      data-slot="progress-capture-foot"
    >
      <div className="flex min-w-0 flex-1 flex-col gap-0.5">
        <p className="m-0 text-small-body leading-snug text-fg">{capture.caption}</p>
        <div className="flex flex-wrap items-center gap-x-2 gap-y-0.5 text-micro text-subtle">
          <span className="tabular-nums">
            {captureIndex + 1} of {total}
          </span>
          <span aria-hidden="true">·</span>
          <FeedClockTime className="text-micro text-subtle" iso={capture.takenAt} />
          <span aria-hidden="true">·</span>
          <button
            className="inline-flex items-center gap-1 rounded-xxs text-muted-foreground outline-none transition-colors hover:text-fg-strong hover:underline focus-visible:shadow-focus-ring"
            data-testid={`capture-message-link-${capture.id}`}
            onClick={() => onJumpToMessage?.(capture.messageSeq)}
            type="button"
          >
            <MessageSquare aria-hidden="true" className="size-3" />
            <span>
              Message <span className="font-mono text-mono-id">#{capture.messageSeq}</span>
            </span>
          </button>
        </div>
      </div>

      {state === "ready" ? (
        <div className="flex shrink-0 items-center gap-1 pt-0.5">
          <Tooltip>
            <TooltipTrigger
              render={
                <Button
                  aria-label={`View ${capture.caption} at full size`}
                  data-testid={`capture-open-viewer-${capture.id}`}
                  onClick={onOpenViewer}
                  size="xs"
                  type="button"
                  variant="quiet"
                />
              }
            >
              <Maximize2 aria-hidden="true" className="size-3" />
              <span>Full size</span>
            </TooltipTrigger>
            <TooltipContent>Open full-size viewer</TooltipContent>
          </Tooltip>
        </div>
      ) : null}
    </div>
  );
}
