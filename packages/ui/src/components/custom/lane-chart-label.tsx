"use client";

import type { ReactNode } from "react";

import { ChevronRight } from "../../icons";
import { cn } from "../../lib/utils";
import { Tooltip, TooltipContent, TooltipTrigger } from "../tooltip";
import { laneChartShortTitle, type LaneChartAttributes } from "./lane-chart-model";

export interface LaneChartLane {
  id: string;
  /** Full lane name. It shows in the tooltip, the detail line and to screen readers. */
  title: string;
  /** Short face name shown in the label column. Defaults to `title`. */
  shortTitle?: string;
  subtitle?: string;
  /** Compact identity, such as an avatar. It is the only label below 22rem of chart width. */
  leading?: ReactNode;
  /**
   * The lane that holds this one. A closed parent draws the spans, marks and arcs of its children;
   * an open parent leaves them to the children, which follow it in `lanes`.
   */
  parent?: string;
  /** A second line under the name, such as what a closed lane holds. */
  summary?: ReactNode;
  /** Replaces the accessible name of the label, when `summary` carries facts that it must say. */
  ariaLabel?: string;
  /** Data attributes of the label control, for the keyboard handling of the caller. */
  attributes?: LaneChartAttributes;
}

export interface LaneChartLabelProps {
  lane: LaneChartLane;
  /** Set when the lane has children: the label opens and closes it. */
  open?: boolean;
  onToggle?: () => void;
  stacks: boolean;
}

/**
 * Identity and short name of a lane in one focusable trigger. The tooltip shows the full name;
 * below 22rem of chart width only the identity shows, unless the chart stacks its labels.
 */
export function LaneChartLabel({ lane, open, onToggle, stacks }: LaneChartLabelProps) {
  const shown = laneChartShortTitle(lane);
  const full = lane.subtitle ? `${lane.title} · ${lane.subtitle}` : lane.title;
  const opens = open !== undefined;
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <button
            {...lane.attributes}
            aria-expanded={open}
            aria-label={lane.ariaLabel ?? (shown === lane.title ? full : `${shown}, ${full}`)}
            className={cn(
              "flex min-w-0 items-center gap-2 rounded-xs text-start outline-none focus-visible:shadow-focus-ring",
              opens ? "cursor-pointer hover:bg-surface-2" : "cursor-default",
              lane.parent && "ps-4"
            )}
            data-slot="lane-chart-lane-label"
            onClick={onToggle}
            type="button"
          />
        }
      >
        {lane.leading ? <span className="shrink-0">{lane.leading}</span> : null}
        <span
          className={cn(
            "min-w-0 flex-1 flex-col",
            lane.leading ? "hidden @min-[22rem]/lane-chart:flex" : "flex",
            stacks && "@max-[30rem]/lane-chart:flex"
          )}
        >
          <span className="truncate text-meta font-medium text-fg">{shown}</span>
          {lane.subtitle ? (
            <span className="truncate text-micro text-subtle">{lane.subtitle}</span>
          ) : null}
          {lane.summary ? (
            <span className="flex min-w-0 items-center gap-2 truncate text-micro text-muted-foreground">
              {lane.summary}
            </span>
          ) : null}
        </span>
        {opens ? (
          <ChevronRight
            aria-hidden="true"
            className={cn("size-3 shrink-0 text-subtle", open && "rotate-90")}
          />
        ) : null}
      </TooltipTrigger>
      <TooltipContent className="max-w-64 wrap-anywhere whitespace-normal">{full}</TooltipContent>
    </Tooltip>
  );
}
