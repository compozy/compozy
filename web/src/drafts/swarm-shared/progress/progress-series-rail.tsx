/**
 * Single series rail for S11 Progress (`US-024`, `US-017`).
 * Master-detail shape: header line + compact 72 × 45 px navigation filmstrip on every
 * series; for the single open series, a full-panel-width (16:10) large preview + caption
 * foot underneath, replaced in place by `<ProgressSeriesCompare>` when comparing.
 */
import { ChevronDown, ChevronRight, Columns2 } from "@compozy/ui/icons";

import {
  Button,
  MediaStrip,
  type MediaStripItem,
  type MediaStripItemState,
  Time,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  cn,
} from "@compozy/ui";

import { AgentAvatar } from "../../always-on-agents-shared/agent-avatar";
import type { SwarmCapture, SwarmCaptureSeries } from "../model";
import { NumberTicker } from "../number-ticker";
import { FeedClockTime } from "../swarm-time";
import { dayKeyForIso } from "../swarm-time-format";
import { clampMediaStripIndex, formatMediaMonthDayClock } from "./media-strip-model";
import { ProgressCaptureFoot } from "./progress-capture-foot";
import { ProgressCapturePreview } from "./progress-capture-preview";
import { ProgressSeriesCompare } from "./progress-series-compare";

export interface ActiveSeriesCompare {
  readonly beforeId: string;
  readonly afterId: string;
  readonly position: number;
}

export interface ProgressSeriesRailProps {
  series: SwarmCaptureSeries;
  isOpen: boolean;
  selectedCaptureId: string;
  captureStates: ReadonlyMap<string, MediaStripItemState>;
  compare: ActiveSeriesCompare | null;
  dimmed?: boolean;
  onToggleOpen: () => void;
  onSelectCapture: (captureId: string) => void;
  onOpenViewer: (captureId: string) => void;
  onRetryCapture: (capture: SwarmCapture) => void;
  onToggleCompare: () => void;
  onComparePositionChange: (next: number) => void;
  onCompareSelectBefore: (captureId: string) => void;
  onCompareSelectAfter: (captureId: string) => void;
  onCompareSwap: () => void;
  onCloseCompare: () => void;
  onSelectMember?: (memberName: string) => void;
  onJumpToMessage?: (seq: number) => void;
}

function resolveCaptureState(
  capture: SwarmCapture,
  overrides: ReadonlyMap<string, MediaStripItemState>
): MediaStripItemState {
  const override = overrides.get(capture.id);
  if (override) return override;
  return capture.failed ? "error" : "ready";
}

function SeriesDateClock({ iso }: { iso: string }) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <button
            className="cursor-default rounded-xxs tabular-nums outline-none focus-visible:shadow-focus-ring"
            type="button"
          />
        }
      >
        <time data-slot="time" dateTime={iso}>
          {formatMediaMonthDayClock(iso)}
        </time>
      </TooltipTrigger>
      <TooltipContent>
        <Time iso={iso} mode="absolute" />
      </TooltipContent>
    </Tooltip>
  );
}

function SeriesTimeRange({
  firstIso,
  lastIso,
  count,
}: {
  firstIso: string;
  lastIso: string;
  count: number;
}) {
  if (count <= 1) return <FeedClockTime iso={firstIso} />;
  const sameDay = dayKeyForIso(firstIso) === dayKeyForIso(lastIso);
  return (
    <>
      {sameDay ? <FeedClockTime iso={firstIso} /> : <SeriesDateClock iso={firstIso} />}
      <span>to</span>
      {sameDay ? <FeedClockTime iso={lastIso} /> : <SeriesDateClock iso={lastIso} />}
    </>
  );
}

interface ComparePair {
  before: SwarmCapture;
  after: SwarmCapture;
  position: number;
}

/** Before defaults to the second-to-last capture and after to the last one. */
function resolveComparePair(
  captures: readonly SwarmCapture[],
  compare: ActiveSeriesCompare
): ComparePair | null {
  const before =
    captures.find(cap => cap.id === compare.beforeId) ?? captures[Math.max(0, captures.length - 2)];
  const after = captures.find(cap => cap.id === compare.afterId) ?? captures.at(-1);
  if (!before || !after) return null;
  return { before, after, position: compare.position };
}

function compareTag(pair: ComparePair | null, captureId: string): string | undefined {
  if (pair?.before.id === captureId) return "Before";
  if (pair?.after.id === captureId) return "After";
  return undefined;
}

function SeriesHeader({
  series,
  isOpen,
  canCompare,
  isComparing,
  onToggleOpen,
  onToggleCompare,
  onSelectMember,
}: {
  series: SwarmCaptureSeries;
  isOpen: boolean;
  canCompare: boolean;
  isComparing: boolean;
  onToggleOpen: () => void;
  onToggleCompare: () => void;
  onSelectMember?: (memberName: string) => void;
}) {
  const { captures } = series;
  const countWord = captures.length === 1 ? "capture" : "captures";
  const firstIso = captures[0]?.takenAt ?? "";
  const lastIso = captures.at(-1)?.takenAt ?? firstIso;
  return (
    <header className="flex flex-col gap-0.5">
      <div className="flex min-w-0 items-center justify-between gap-2">
        <div className="flex min-w-0 flex-1 items-center gap-1.5">
          <h3 className="m-0 flex min-w-0">
            <button
              aria-expanded={isOpen}
              className="group/toggle flex min-w-0 items-center gap-1.5 rounded-xs text-left outline-none focus-visible:shadow-focus-ring"
              data-testid={`series-toggle-${series.id}`}
              onClick={onToggleOpen}
              type="button"
            >
              {isOpen ? (
                <ChevronDown aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
              ) : (
                <ChevronRight aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
              )}
              <Tooltip>
                <TooltipTrigger
                  render={
                    <span className="min-w-0 truncate text-item-title font-medium text-fg-strong group-hover/toggle:underline" />
                  }
                >
                  {series.title}
                </TooltipTrigger>
                <TooltipContent>{series.title}</TooltipContent>
              </Tooltip>
            </button>
          </h3>
          <span className="inline-flex shrink-0 items-baseline gap-1 text-micro text-subtle tabular-nums">
            <NumberTicker value={captures.length} />
            <span>{countWord}</span>
          </span>
        </div>

        {canCompare ? (
          <Button
            aria-pressed={isComparing}
            className={cn(isComparing && "bg-selected text-fg-strong")}
            data-testid={`series-compare-toggle-${series.id}`}
            onClick={onToggleCompare}
            size="xs"
            type="button"
            variant={isComparing ? "secondary" : "quiet"}
          >
            <Columns2 aria-hidden="true" className="size-3" />
            <span>{isComparing ? "Comparing" : "Compare"}</span>
          </Button>
        ) : null}
      </div>

      <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5 pl-5 text-micro text-muted-foreground">
        <Tooltip>
          <TooltipTrigger
            render={
              <button
                className="inline-flex max-w-36 items-center gap-1.5 rounded-xs text-fg-2 outline-none hover:text-fg-strong hover:underline focus-visible:shadow-focus-ring"
                data-testid={`series-member-${series.id}`}
                onClick={() => onSelectMember?.(series.memberName)}
                type="button"
              />
            }
          >
            <AgentAvatar
              appearance={{ avatar: "generated", seed: series.memberName }}
              label={series.memberName}
              quietIdle
              size={16}
              still
            />
            <span className="truncate">{series.memberName}</span>
          </TooltipTrigger>
          <TooltipContent>{series.memberName}</TooltipContent>
        </Tooltip>
        <span aria-hidden="true" className="text-subtle">
          ·
        </span>
        <span className="inline-flex min-w-0 flex-wrap items-center gap-1 text-micro text-subtle">
          <SeriesTimeRange count={captures.length} firstIso={firstIso} lastIso={lastIso} />
        </span>
      </div>
    </header>
  );
}

/** Caption foot and large preview for the selected capture of the open series. */
function SeriesOpenPreview({
  capture,
  captureIndex,
  total,
  state,
  onOpenViewer,
  onRetryCapture,
  onJumpToMessage,
}: {
  capture: SwarmCapture;
  captureIndex: number;
  total: number;
  state: MediaStripItemState;
  onOpenViewer: (captureId: string) => void;
  onRetryCapture: (capture: SwarmCapture) => void;
  onJumpToMessage?: (seq: number) => void;
}) {
  return (
    <div className="flex flex-col gap-1.5" data-slot="progress-open-preview">
      <ProgressCaptureFoot
        capture={capture}
        captureIndex={captureIndex}
        onJumpToMessage={onJumpToMessage}
        onOpenViewer={() => onOpenViewer(capture.id)}
        state={state}
        total={total}
      />
      <ProgressCapturePreview
        capture={capture}
        onOpenViewer={() => onOpenViewer(capture.id)}
        onRetry={() => onRetryCapture(capture)}
        state={state}
      />
    </div>
  );
}

/** Index of the selected capture, or the newest capture when the id is unknown. */
function selectedCaptureIndex(captures: readonly SwarmCapture[], captureId: string): number {
  const foundIdx = captures.findIndex(cap => cap.id === captureId);
  return clampMediaStripIndex(foundIdx >= 0 ? foundIdx : captures.length - 1, captures.length);
}

/** Open series detail: the compare view while comparing, else the selected capture preview. */
function SeriesOpenDetail({
  pair,
  captures,
  captureStates,
  selectedCapture,
  captureIndex,
  seriesTitle,
  onOpenViewer,
  onRetryCapture,
  onJumpToMessage,
  onComparePositionChange,
  onCompareSelectBefore,
  onCompareSelectAfter,
  onCompareSwap,
  onCloseCompare,
}: Pick<
  ProgressSeriesRailProps,
  | "captureStates"
  | "onOpenViewer"
  | "onRetryCapture"
  | "onJumpToMessage"
  | "onComparePositionChange"
  | "onCompareSelectBefore"
  | "onCompareSelectAfter"
  | "onCompareSwap"
  | "onCloseCompare"
> & {
  pair: ComparePair | null;
  captures: readonly SwarmCapture[];
  selectedCapture: SwarmCapture;
  captureIndex: number;
  seriesTitle: string;
}) {
  if (!pair) {
    return (
      <SeriesOpenPreview
        capture={selectedCapture}
        captureIndex={captureIndex}
        onJumpToMessage={onJumpToMessage}
        onOpenViewer={onOpenViewer}
        onRetryCapture={onRetryCapture}
        state={resolveCaptureState(selectedCapture, captureStates)}
        total={captures.length}
      />
    );
  }
  return (
    <ProgressSeriesCompare
      afterCapture={pair.after}
      afterState={resolveCaptureState(pair.after, captureStates)}
      beforeCapture={pair.before}
      beforeState={resolveCaptureState(pair.before, captureStates)}
      captures={captures}
      onClose={onCloseCompare}
      onPositionChange={onComparePositionChange}
      onSelectAfter={onCompareSelectAfter}
      onSelectBefore={onCompareSelectBefore}
      onSwap={onCompareSwap}
      position={pair.position}
      seriesTitle={seriesTitle}
    />
  );
}

export function ProgressSeriesRail({
  series,
  isOpen,
  selectedCaptureId,
  captureStates,
  compare,
  dimmed = false,
  onToggleOpen,
  onSelectCapture,
  onOpenViewer,
  onRetryCapture,
  onToggleCompare,
  onComparePositionChange,
  onCompareSelectBefore,
  onCompareSelectAfter,
  onCompareSwap,
  onCloseCompare,
  onSelectMember,
  onJumpToMessage,
}: ProgressSeriesRailProps) {
  const { captures } = series;
  const selectedIndex = selectedCaptureIndex(captures, selectedCaptureId);
  const selectedCapture = captures[selectedIndex];
  if (!selectedCapture) return null;

  const canCompare = captures.length >= 2;
  const pair = isOpen && canCompare && compare ? resolveComparePair(captures, compare) : null;
  const isComparing = pair !== null;
  const pairedIndex = pair ? captures.findIndex(cap => cap.id === pair.before.id) : null;

  const stripItems: MediaStripItem[] = captures.map(cap => ({
    id: cap.id,
    src: cap.src,
    alt: cap.caption,
    caption: cap.caption,
    timestamp: cap.takenAt,
    state: resolveCaptureState(cap, captureStates),
    width: cap.width,
    height: cap.height,
    tag: compareTag(pair, cap.id),
  }));

  const countWord = captures.length === 1 ? "capture" : "captures";

  return (
    <section
      aria-label={`${series.title}, ${captures.length} ${countWord}`}
      className={cn(
        "flex flex-col gap-1.5 border-b border-line px-4 py-2.5 transition-opacity duration-fast ease-out last:border-b-0",
        dimmed && "opacity-40"
      )}
      data-comparing={isComparing ? "true" : undefined}
      data-dimmed={dimmed ? "true" : undefined}
      data-open={isOpen ? "true" : "false"}
      data-series-id={series.id}
      data-slot="progress-series-rail"
    >
      <SeriesHeader
        canCompare={canCompare}
        isComparing={isComparing}
        isOpen={isOpen}
        onSelectMember={onSelectMember}
        onToggleCompare={onToggleCompare}
        onToggleOpen={onToggleOpen}
        series={series}
      />

      <MediaStrip
        ariaLabel={`${series.title} captures`}
        featureLast={false}
        items={stripItems}
        onActivateItem={(_idx, item) => onOpenViewer(item.id)}
        onRetryItem={item => {
          const cap = captures.find(entry => entry.id === item.id);
          if (cap) onRetryCapture(cap);
        }}
        onSelectIndex={(_idx, item) => onSelectCapture(item.id)}
        pairedIndex={pairedIndex}
        selectedIndex={selectedIndex}
      />

      {isOpen ? (
        <SeriesOpenDetail
          captureIndex={selectedIndex}
          captureStates={captureStates}
          captures={captures}
          onCloseCompare={onCloseCompare}
          onComparePositionChange={onComparePositionChange}
          onCompareSelectAfter={onCompareSelectAfter}
          onCompareSelectBefore={onCompareSelectBefore}
          onCompareSwap={onCompareSwap}
          onJumpToMessage={onJumpToMessage}
          onOpenViewer={onOpenViewer}
          onRetryCapture={onRetryCapture}
          pair={pair}
          selectedCapture={selectedCapture}
          seriesTitle={series.title}
        />
      ) : null}
    </section>
  );
}
