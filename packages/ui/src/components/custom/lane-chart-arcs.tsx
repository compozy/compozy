"use client";

import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/ui_content";
import { useLocale } from "@compozy/i18n/react";
import { cn } from "../../lib/utils";
import { Tooltip, TooltipContent, TooltipTrigger } from "../tooltip";
import { formatLaneClock, laneAxisCssAt, type LaneAxisBreak } from "./lane-chart-axis";
import { groupLaneArcs, type LaneArcGroup, type LaneChartArc } from "./lane-chart-arc-groups";
import type { LaneChartInspection, LaneChartLane } from "./lane-chart-lane";
import { laneChartShortTitle } from "./lane-chart-model";

export type { LaneChartArc, LaneChartArcKind } from "./lane-chart-arc-groups";

export interface LaneChartMilestone {
  id: string;
  lane: string;
  /** ISO 8601 timestamp of the milestone (for example a squash commit). */
  at: string;
  label: string;
  /** Short monospace code shown in tooltip and detail (for example `"e12f94b"`). */
  code?: string;
}

const LANE_STRIDE_PX = 46;
const LANE_MID_Y_PX = 23;
const ARC_VIEW_W = 1000;

export interface LaneChartArcsOverlayProps {
  lanes: readonly LaneChartLane[];
  arcs: readonly LaneChartArc[];
  breaks: readonly LaneAxisBreak[];
  fromMs: number;
  toMs: number;
  cursorMs: number;
  inspectedId: string | null;
  onInspect: (item: LaneChartInspection) => void;
}

function laneMidY(index: number): number {
  return index * LANE_STRIDE_PX + LANE_MID_Y_PX;
}

/** A single arc bends like the prototype; a group draws one straight trunk to its farthest lane. */
function groupPath(group: LaneArcGroup): string {
  const x = group.point.frac * ARC_VIEW_W;
  const y1 = laneMidY(group.fromIdx);
  const y2 = laneMidY(group.farIdx);
  if (group.members.length > 1) return `M ${x} ${y1} L ${x} ${y2}`;
  const bend = group.kind === "return" ? -28 : 24;
  const cx = Math.max(8, Math.min(ARC_VIEW_W - 8, x + bend));
  return `M ${x} ${y1} Q ${cx} ${(y1 + y2) / 2} ${x} ${y2}`;
}

interface GroupNames {
  /** Short names for the handle and tooltip. */
  from: string;
  to: string;
  /** Full names for the detail line. */
  fullFrom: string;
  fullTo: string;
  /** Each target with its time, for a group's detail. */
  members: string;
}

function groupNames(
  group: LaneArcGroup,
  shortName: ReadonlyMap<string, string>,
  fullName: ReadonlyMap<string, string>,
  locale: Locale
): GroupNames {
  const short = (id: string) => shortName.get(id) ?? id;
  const full = (id: string) => fullName.get(id) ?? id;
  const targets = group.members.map(member => member.arc.toLane);
  return {
    from: short(group.fromLane),
    to: targets.map(short).join(", "),
    fullFrom: full(group.fromLane),
    fullTo: targets.map(full).join(", "),
    members: group.members
      .map(member => `${short(member.arc.toLane)} ${formatLaneClock(member.atMs, locale)}`)
      .join(", "),
  };
}

function inspection(group: LaneArcGroup, names: GroupNames, locale: Locale): LaneChartInspection {
  const single = group.members.length === 1 ? group.members[0] : undefined;
  return {
    id: group.id,
    laneTitle: m.ui_content_time_range(
      { fullFrom: names.fullFrom, fullTo: names.fullTo },
      { locale }
    ),
    label: group.label,
    detail: single
      ? `${single.arc.detail ?? group.label} · ${formatLaneClock(single.atMs, locale)}`
      : names.members,
  };
}

function ArcHandle({
  group,
  names,
  totalBreaks,
  selected,
  onInspect,
}: {
  group: LaneArcGroup;
  names: GroupNames;
  totalBreaks: number;
  selected: boolean;
  onInspect: (item: LaneChartInspection) => void;
}) {
  const locale = useLocale();
  const isReturn = group.kind === "return";
  const count = group.members.length;
  const midY = (laneMidY(group.fromIdx) + laneMidY(group.nearIdx)) / 2;
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <button
            aria-label={m.ui_content_arc_description(
              {
                label: group.label,
                from: names.from,
                to: names.to,
                laneClock: formatLaneClock(group.atMs, locale),
              },
              { locale }
            )}
            aria-pressed={selected}
            className={cn(
              "pointer-events-auto absolute -translate-x-1/2 -translate-y-1/2 rounded-pill border px-1.5 py-0.5 text-micro leading-none whitespace-nowrap tabular-nums outline-none",
              "transition-colors duration-fast focus-visible:shadow-focus-ring",
              selected
                ? "border-line-focus bg-selected font-medium text-fg-strong"
                : isReturn
                  ? "border-line-strong bg-canvas font-medium text-fg hover:bg-surface-2"
                  : "border-line bg-canvas text-muted-foreground hover:bg-surface-2 hover:text-fg"
            )}
            data-arc-count={count > 1 ? count : undefined}
            data-arc-kind={group.kind}
            data-slot="lane-chart-arc-handle"
            onClick={() => onInspect(inspection(group, names, locale))}
            style={{ left: laneAxisCssAt(group.point, totalBreaks), top: midY }}
            type="button"
          />
        }
      >
        {isReturn ? "↩" : "→"}
        {count > 1 ? ` ${count}` : null}
      </TooltipTrigger>
      <TooltipContent className="max-w-64 whitespace-normal">
        <div className="flex flex-col gap-0.5">
          <span className="font-medium text-fg-strong">{group.label}</span>
          <span className="text-micro text-muted-foreground">
            {count > 1
              ? m.ui_content_time_range({ fullFrom: names.from, fullTo: names.members }, { locale })
              : m.ui_content_arc_time(
                  {
                    from: names.from,
                    to: names.to,
                    laneClock: formatLaneClock(group.atMs, locale),
                  },
                  { locale }
                )}
          </span>
        </div>
      </TooltipContent>
    </Tooltip>
  );
}

/**
 * Cross-lane handoff and send-back connector overlay for `LaneChart`, ported from AffectUI
 * `agent-lanes-clean.tsx` and `handoff-swimlanes-clean.tsx`. Arcs that leave one lane at nearly
 * the same time join one connector with a count, so bursts do not stack vertical lines. All arcs
 * stay neutral so return paths stay legible without adding red/amber noise.
 */
export function LaneChartArcsOverlay({
  lanes,
  arcs,
  breaks,
  fromMs,
  toMs,
  cursorMs,
  inspectedId,
  onInspect,
}: LaneChartArcsOverlayProps) {
  const locale = useLocale();
  const laneIndex = new Map(lanes.map((lane, idx) => [lane.id, idx]));
  const shortName = new Map(lanes.map(lane => [lane.id, laneChartShortTitle(lane)]));
  const fullName = new Map(lanes.map(lane => [lane.id, lane.title]));
  const totalHeight = Math.max(LANE_STRIDE_PX, lanes.length * LANE_STRIDE_PX);
  const groups = groupLaneArcs(arcs, laneIndex, { fromMs, toMs, cursorMs, breaks }, locale);

  if (groups.length === 0) return null;

  return (
    <div
      className="pointer-events-none absolute inset-y-0 right-0 left-[50px] z-30 @min-[22rem]/lane-chart:left-[128px]"
      data-slot="lane-chart-arcs"
    >
      <svg
        aria-hidden="true"
        className="h-full w-full overflow-visible"
        preserveAspectRatio="none"
        viewBox={`0 0 ${ARC_VIEW_W} ${totalHeight}`}
      >
        {groups.map(group => {
          const isReturn = group.kind === "return";
          const selected = inspectedId === group.id;
          return (
            <path
              className={cn(
                "fill-none transition-colors duration-fast",
                selected ? "stroke-fg-strong" : isReturn ? "stroke-fg-2" : "stroke-line-strong"
              )}
              d={groupPath(group)}
              data-arc-group={group.id}
              key={group.id}
              strokeDasharray={isReturn ? "4 3" : undefined}
              strokeWidth={selected ? 2 : 1.35}
              vectorEffect="non-scaling-stroke"
            />
          );
        })}
      </svg>

      {groups.map(group =>
        group.members.length > 1
          ? group.members.map(member => (
              <span
                aria-hidden="true"
                className="absolute size-1.5 -translate-x-1/2 -translate-y-1/2 rounded-pill bg-fg-2 ring-2 ring-canvas-soft"
                data-slot="lane-chart-arc-target"
                key={`target-${member.arc.id}`}
                style={{
                  left: laneAxisCssAt(group.point, breaks.length),
                  top: laneMidY(member.toIdx),
                }}
              />
            ))
          : null
      )}

      {groups.map(group => (
        <ArcHandle
          group={group}
          key={`handle-${group.id}`}
          names={groupNames(group, shortName, fullName, locale)}
          onInspect={onInspect}
          selected={inspectedId === group.id}
          totalBreaks={breaks.length}
        />
      ))}
    </div>
  );
}
