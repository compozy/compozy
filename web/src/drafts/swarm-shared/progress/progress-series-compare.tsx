/**
 * Inline Compare workbench rendered inside a series rail when compare mode is active.
 * One elevated surface (`bg-canvas-soft shadow-card`) with Before/After capture pickers,
 * a swap action, and the generic `<ImageCompare>` primitive.
 */
import { ArrowRightLeft, Check, ChevronDown, X } from "@compozy/ui/icons";

import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Time,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";

import type { SwarmCapture } from "../model";
import { ImageCompare, type ImageCompareSide } from "./image-compare";
import { formatMediaClockTime, type MediaStripItemState } from "./media-strip-model";

export interface ProgressSeriesCompareProps {
  seriesTitle: string;
  captures: readonly SwarmCapture[];
  beforeCapture: SwarmCapture;
  afterCapture: SwarmCapture;
  beforeState: MediaStripItemState;
  afterState: MediaStripItemState;
  position: number;
  onPositionChange: (next: number) => void;
  onSelectBefore: (captureId: string) => void;
  onSelectAfter: (captureId: string) => void;
  onSwap: () => void;
  onClose: () => void;
}

function CaptureSidePicker({
  sideLabel,
  selected,
  captures,
  disabledId,
  testId,
  onSelect,
}: {
  sideLabel: "Before" | "After";
  selected: SwarmCapture;
  captures: readonly SwarmCapture[];
  disabledId: string;
  testId: string;
  onSelect: (captureId: string) => void;
}) {
  const selectedClock = formatMediaClockTime(selected.takenAt);
  return (
    <DropdownMenu>
      <Tooltip>
        <TooltipTrigger
          render={
            <DropdownMenuTrigger
              aria-label={`${sideLabel}: ${selectedClock} ${selected.caption}`}
              render={
                <Button
                  className="min-w-0 flex-1 justify-between gap-1 px-2"
                  data-testid={testId}
                  size="xs"
                  type="button"
                  variant="secondary"
                />
              }
            >
              <span className="flex min-w-0 items-center gap-1.5 truncate">
                <time
                  className="shrink-0 text-subtle tabular-nums"
                  data-slot="time"
                  dateTime={selected.takenAt}
                >
                  {selectedClock}
                </time>
                <span className="truncate text-fg-strong">{selected.caption}</span>
              </span>
              <ChevronDown aria-hidden="true" className="size-3 shrink-0 text-subtle" />
            </DropdownMenuTrigger>
          }
        />
        <TooltipContent className="max-w-72">
          <span className="flex flex-col gap-0.5">
            <span>{selected.caption}</span>
            <span className="text-subtle">
              {sideLabel} · <Time iso={selected.takenAt} mode="absolute" />
            </span>
          </span>
        </TooltipContent>
      </Tooltip>
      <DropdownMenuContent align="start" className="max-h-64 w-72 overflow-y-auto">
        {captures.map((cap, idx) => {
          const isSelected = cap.id === selected.id;
          const isOtherSide = cap.id === disabledId;
          return (
            <DropdownMenuItem
              disabled={isOtherSide}
              key={cap.id}
              onClick={() => onSelect(cap.id)}
            >
              <span className="w-5 shrink-0 text-micro text-subtle tabular-nums">{idx + 1}.</span>
              <span className="min-w-0 flex-1 truncate">{cap.caption}</span>
              <time
                className="shrink-0 text-micro text-subtle tabular-nums"
                data-slot="time"
                dateTime={cap.takenAt}
              >
                {formatMediaClockTime(cap.takenAt)}
              </time>
              {isSelected ? (
                <Check aria-hidden="true" className="size-3.5 shrink-0 text-fg-strong" />
              ) : null}
            </DropdownMenuItem>
          );
        })}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function toCompareSide(
  capture: SwarmCapture,
  label: "Before" | "After",
  state: MediaStripItemState
): ImageCompareSide {
  return {
    id: capture.id,
    src: capture.src,
    alt: capture.caption,
    label,
    caption: capture.caption,
    timestamp: capture.takenAt,
    state,
    width: capture.width,
    height: capture.height,
  };
}

export function ProgressSeriesCompare({
  seriesTitle,
  captures,
  beforeCapture,
  afterCapture,
  beforeState,
  afterState,
  position,
  onPositionChange,
  onSelectBefore,
  onSelectAfter,
  onSwap,
  onClose,
}: ProgressSeriesCompareProps) {
  return (
    <div
      className="flex flex-col gap-1.5 rounded-md bg-canvas-soft p-2 shadow-card"
      data-slot="progress-compare-workbench"
      data-testid="progress-compare-workbench"
    >
      <div className="flex items-center gap-1.5">
        <CaptureSidePicker
          captures={captures}
          disabledId={afterCapture.id}
          onSelect={onSelectBefore}
          selected={beforeCapture}
          sideLabel="Before"
          testId="compare-pick-before"
        />

        <Tooltip>
          <TooltipTrigger
            render={
              <Button
                aria-label="Swap before and after captures"
                data-testid="compare-swap"
                onClick={onSwap}
                size="icon-xs"
                type="button"
                variant="quiet"
              />
            }
          >
            <ArrowRightLeft aria-hidden="true" className="size-3" />
          </TooltipTrigger>
          <TooltipContent>Swap sides</TooltipContent>
        </Tooltip>

        <CaptureSidePicker
          captures={captures}
          disabledId={beforeCapture.id}
          onSelect={onSelectAfter}
          selected={afterCapture}
          sideLabel="After"
          testId="compare-pick-after"
        />

        <Tooltip>
          <TooltipTrigger
            render={
              <Button
                aria-label="Close compare view"
                data-testid="compare-close"
                onClick={onClose}
                size="icon-xs"
                type="button"
                variant="quiet"
              />
            }
          >
            <X aria-hidden="true" className="size-3.5" />
          </TooltipTrigger>
          <TooltipContent>Close compare</TooltipContent>
        </Tooltip>
      </div>

      <ImageCompare
        after={toCompareSide(afterCapture, "After", afterState)}
        ariaLabel={`Compare captures in ${seriesTitle}`}
        before={toCompareSide(beforeCapture, "Before", beforeState)}
        onValueChange={onPositionChange}
        showHeader={false}
        value={position}
      />
    </div>
  );
}
