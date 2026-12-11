/**
 * One live lane of `ActivityLaneChart`: the member label that highlights related lanes, and the
 * lane's span blocks and milestone ticks on the shared time axis.
 */
import { Tooltip, TooltipContent, TooltipTrigger, cn, type AgentAvatarState } from "@compozy/ui";

import { AgentAvatar } from "../../always-on-agents-shared/agent-avatar";
import type { SwarmMember } from "../model";
import type { AxisScale } from "./activity-axis";
import { NEEDS_YOU_FLAG_WIDTH_PX, type LaneRowModel } from "./activity-model";
import type { LaneGridKeyboardState } from "./hooks/use-lane-grid-keyboard";
import { LaneBlockPopover } from "./lane-block-popover";
import { LaneMilestoneTicks } from "./lane-chart-parts";

function memberAvatarState(row: LaneRowModel): AgentAvatarState | undefined {
  if (row.currentTone === "needs_you") return "needs-you";
  if (row.currentTone === "failed") return "failed";
  if (row.currentTone === "working") return "working";
  return undefined;
}

function memberRoleSuffix(member: SwarmMember): string {
  if (member.role === "lead") return ", lead";
  if (member.role === "helper") return ", helper";
  return "";
}

function MemberRoleNote({ member }: { member: SwarmMember }) {
  if (member.role === "lead") return <span className="ml-1.5 text-subtle">Lead</span>;
  if (member.role === "helper" && member.helperOf) {
    return <span className="ml-1.5 text-subtle">Helper of {member.helperOf}</span>;
  }
  return null;
}

/** Pixels a span yields on its right so a following needs-you flag stays readable. */
function spanRightInset(
  row: LaneRowModel,
  spanIdx: number,
  scale: AxisScale,
  trackWidth: number
): number {
  const span = row.spans[spanIdx];
  const nextSpan = row.spans[spanIdx + 1];
  if (!span || nextSpan?.tone !== "needs_you") return 0;
  const flagLeftPx = scale.xPx(nextSpan.toMs, trackWidth) - NEEDS_YOU_FLAG_WIDTH_PX - 4;
  const spanRightPx = scale.xPx(span.toMs, trackWidth);
  return Math.max(0, Math.ceil(spanRightPx - flagLeftPx));
}

export interface ActivityLaneRowProps {
  row: LaneRowModel;
  related: boolean;
  highlighted: boolean;
  popoverSide: "top" | "bottom";
  motionMode: "live" | "still";
  scale: AxisScale;
  trackWidth: number;
  grid: LaneGridKeyboardState;
  onToggleHighlight: (laneId: string) => void;
}

export function ActivityLaneRow({
  row,
  related,
  highlighted,
  popoverSide,
  motionMode,
  scale,
  trackWidth,
  grid,
  onToggleHighlight,
}: ActivityLaneRowProps) {
  const isHelper = row.member.role === "helper";
  return (
    <li
      className={cn(
        "grid min-h-8 flex-1 grid-cols-[44px_minmax(0,1fr)] items-center transition-opacity duration-fast ease-out hover:bg-surface-2/30 @min-[480px]/activity:grid-cols-[156px_minmax(0,1fr)]",
        !related && "opacity-35"
      )}
      data-lane-id={row.id}
    >
      <Tooltip>
        <TooltipTrigger
          render={
            <button
              aria-label={`${row.member.name}${memberRoleSuffix(row.member)}`}
              aria-pressed={highlighted}
              className={cn(
                "flex h-full min-w-0 items-center justify-center gap-2 px-2 text-left outline-none transition-colors hover:bg-surface-2 focus-visible:shadow-focus-inset @min-[480px]/activity:justify-start @min-[480px]/activity:px-2.5",
                isHelper && "@min-[480px]/activity:pl-5",
                highlighted && "bg-selected"
              )}
              data-testid={`lane-label-${row.id}`}
              onClick={() => onToggleHighlight(row.id)}
              type="button"
            />
          }
        >
          <AgentAvatar
            appearance={{ avatar: "generated", seed: row.member.name }}
            label={row.member.name}
            quietIdle
            size={20}
            state={memberAvatarState(row)}
            still={motionMode === "still" || row.currentTone !== "working"}
          />
          <span className="hidden min-w-0 flex-1 truncate text-small-body font-medium text-fg-strong @min-[480px]/activity:block">
            {row.member.name}
          </span>
        </TooltipTrigger>
        <TooltipContent side="right">
          <span className="font-medium text-fg-strong">{row.member.name}</span>
          <MemberRoleNote member={row.member} />
          <span className="block text-micro text-muted-foreground">{row.member.statusLine}</span>
        </TooltipContent>
      </Tooltip>

      <div className="relative h-full">
        <span className="sr-only">{row.srSummary}</span>
        {row.spans.map((span, spanIdx) => (
          <LaneBlockPopover
            key={span.id}
            member={row.member}
            motionMode={motionMode}
            onFocus={grid.handleBlockFocus}
            onKeyDown={grid.handleBlockKeyDown}
            onOpenChange={next => grid.setOpenBlockId(next ? span.id : null)}
            open={grid.openBlockId === span.id}
            popoverSide={popoverSide}
            registerEl={grid.registerBlockEl}
            rightInsetPx={spanRightInset(row, spanIdx, scale, trackWidth)}
            scale={scale}
            span={span}
            tabIndex={grid.activeBlockId === span.id ? 0 : -1}
            trackWidth={trackWidth}
          />
        ))}
        <LaneMilestoneTicks marks={row.marks} scale={scale} />
      </div>
    </li>
  );
}
