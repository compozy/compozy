/**
 * Full-size capture viewer dialog for S11 Progress (`US-024 AC-3`, `AC-4`).
 * Composes the production `PanelMediaViewer` (Previous/Next, arrow keys, failed-image Retry) and
 * adds the swarm facts the Progress tab shows: author, time, size, the message jump and the
 * switch straight into Compare mode.
 */
import { Columns2, MessageSquare } from "@compozy/ui/icons";

import { Button, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";

import { PanelMediaViewer } from "@/systems/session-panels/components/panel-media-viewer";

import { AgentAvatar } from "../../always-on-agents-shared/agent-avatar";
import type { SwarmCapture, SwarmCaptureSeries } from "../model";
import { FeedClockTime } from "../swarm-time";
import { formatMediaDimensions, type MediaStripItemState } from "./media-strip-model";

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

function Dot() {
  return (
    <span aria-hidden="true" className="text-subtle">
      ·
    </span>
  );
}

function ViewerDescription({
  capture,
  onSelectMember,
}: {
  capture: SwarmCapture;
  onSelectMember?: (memberName: string) => void;
}) {
  const dimensions = formatMediaDimensions(capture.width, capture.height);
  return (
    <>
      <Dot />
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
      <Dot />
      <FeedClockTime className="text-micro text-muted-foreground" iso={capture.takenAt} />
      {dimensions ? (
        <>
          <Dot />
          <span className="tabular-nums">{dimensions}</span>
        </>
      ) : null}
    </>
  );
}

function ViewerActions({
  series,
  capture,
  index,
  onCompareCapture,
  onJumpToMessage,
}: {
  series: SwarmCaptureSeries;
  capture: SwarmCapture;
  index: number;
  onCompareCapture?: (series: SwarmCaptureSeries, captureIndex: number) => void;
  onJumpToMessage?: (seq: number) => void;
}) {
  return (
    <>
      {series.captures.length >= 2 && onCompareCapture ? (
        <Button
          data-testid="media-viewer-compare"
          onClick={() => onCompareCapture(series, index)}
          size="sm"
          type="button"
          variant="secondary"
        >
          <Columns2 aria-hidden="true" className="size-3.5" />
          {index > 0 ? "Compare with previous" : "Compare with next"}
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
    </>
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
  if (!series || series.captures.length === 0) return null;
  const items = series.captures.map((capture, index) => ({
    id: capture.id,
    capture,
    caption: capture.caption,
    // The selected capture follows its declared state; a failed one has no image to load.
    src: index === captureIndex && captureState !== "ready" ? null : capture.src,
    width: capture.width,
    height: capture.height,
  }));

  return (
    <PanelMediaViewer
      index={captureIndex}
      items={items}
      onIndexChange={onSelectIndex}
      onOpenChange={onOpenChange}
      onRetry={item => onRetryCapture(item.capture)}
      open={open}
      renderActions={(item, index) => (
        <ViewerActions
          capture={item.capture}
          index={index}
          onCompareCapture={onCompareCapture}
          onJumpToMessage={onJumpToMessage}
          series={series}
        />
      )}
      renderDescription={item => (
        <ViewerDescription capture={item.capture} onSelectMember={onSelectMember} />
      )}
      title={series.title}
    />
  );
}
