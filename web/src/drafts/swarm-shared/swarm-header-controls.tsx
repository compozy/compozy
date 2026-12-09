/**
 * Title selector and icon-only control cluster for `SwarmHeader`.
 * Every control uses a `Tooltip` and `aria-label`; no text buttons inside the header.
 */
import {
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  MessageSquare,
  MoreHorizontal,
  Pause,
  Play,
  SlidersHorizontal,
  Square,
} from "@compozy/ui/icons";

import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  formatAbsoluteTime,
} from "@compozy/ui";

import type { EarlierSwarmRef, SwarmSnapshot } from "./model";
import { formatShortDate } from "./swarm-time-format";

export function SwarmTitleControl({
  title,
  earlierSwarms,
  onSelectEarlier,
}: {
  title: string;
  earlierSwarms: readonly EarlierSwarmRef[];
  onSelectEarlier?: (earlier: EarlierSwarmRef) => void;
}) {
  if (earlierSwarms.length === 0) {
    return (
      <h2 className="m-0 flex min-w-0 text-item-title font-semibold tracking-tight text-fg-strong">
        <Tooltip>
          <TooltipTrigger
            render={
              <button
                className="min-w-0 cursor-default truncate text-left focus-visible:shadow-focus-ring focus-visible:outline-none"
                type="button"
              />
            }
          >
            {title}
          </TooltipTrigger>
          <TooltipContent>{title}</TooltipContent>
        </Tooltip>
      </h2>
    );
  }

  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <button
            className="inline-flex min-w-0 items-center gap-1 rounded-sm text-left text-item-title font-semibold tracking-tight text-fg-strong outline-none hover:text-fg focus-visible:shadow-focus-ring"
            data-testid="swarm-earlier-selector"
            type="button"
          />
        }
      >
        <span className="truncate">{title}</span>
        <ChevronDown aria-hidden="true" className="size-3.5 shrink-0 text-muted-foreground" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="w-80">
        <DropdownMenuItem className="gap-2" disabled>
          <span className="min-w-0 flex-1 truncate font-medium text-fg-strong">{title}</span>
          <span className="shrink-0 text-micro text-subtle">Current</span>
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        {earlierSwarms.map(item => (
          <Tooltip key={item.id}>
            <TooltipTrigger
              render={
                <DropdownMenuItem className="gap-2" onClick={() => onSelectEarlier?.(item)} />
              }
            >
              <span className="min-w-0 flex-1 truncate">{item.title}</span>
              <span className="flex shrink-0 items-center gap-1.5 text-micro text-subtle">
                <span className="text-faint">Read-only</span>
                <span aria-hidden="true" className="text-faint">
                  ·
                </span>
                <time className="tabular-nums" data-slot="time" dateTime={item.finishedAt}>
                  {formatShortDate(item.finishedAt)}
                </time>
              </span>
            </TooltipTrigger>
            <TooltipContent side="right">{formatAbsoluteTime(item.finishedAt)}</TooltipContent>
          </Tooltip>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

export interface HeaderIconControlsProps {
  swarm: SwarmSnapshot;
  isFinished: boolean;
  showExpandToggle: boolean;
  expanded: boolean;
  onToggleExpanded: () => void;
  onPauseToggle?: () => void;
  onMessageEveryone?: () => void;
  onStopSwarm?: () => void;
  onFinishSwarm?: () => void;
  onOpenLimits?: () => void;
}

export function HeaderIconControls({
  swarm,
  isFinished,
  showExpandToggle,
  expanded,
  onToggleExpanded,
  onPauseToggle,
  onMessageEveryone,
  onStopSwarm,
  onFinishSwarm,
  onOpenLimits,
}: HeaderIconControlsProps) {
  const paused = swarm.state === "paused";
  return (
    <div className="flex shrink-0 items-center gap-0.5">
      {!isFinished ? (
        <>
          <Tooltip>
            <TooltipTrigger
              render={
                <Button
                  aria-label={paused ? "Resume swarm" : "Pause swarm"}
                  data-testid="swarm-pause-toggle"
                  onClick={onPauseToggle}
                  size="icon-xs"
                  type="button"
                  variant="quiet"
                />
              }
            >
              {paused ? (
                <Play aria-hidden="true" className="size-3.5" />
              ) : (
                <Pause aria-hidden="true" className="size-3.5" />
              )}
            </TooltipTrigger>
            <TooltipContent>{paused ? "Resume swarm" : "Pause swarm"}</TooltipContent>
          </Tooltip>

          <Tooltip>
            <TooltipTrigger
              render={
                <Button
                  aria-label="Message everyone"
                  data-testid="swarm-message-everyone"
                  onClick={onMessageEveryone}
                  size="icon-xs"
                  type="button"
                  variant="quiet"
                />
              }
            >
              <MessageSquare aria-hidden="true" className="size-3.5" />
            </TooltipTrigger>
            <TooltipContent>Message everyone</TooltipContent>
          </Tooltip>

          <DropdownMenu>
            <Tooltip>
              <TooltipTrigger
                render={
                  <DropdownMenuTrigger
                    aria-label="More swarm controls"
                    data-testid="swarm-more-menu"
                    render={<Button size="icon-xs" type="button" variant="quiet" />}
                  />
                }
              >
                <MoreHorizontal aria-hidden="true" className="size-3.5" />
              </TooltipTrigger>
              <TooltipContent>More swarm controls</TooltipContent>
            </Tooltip>
            <DropdownMenuContent align="end" className="min-w-44">
              <DropdownMenuItem onClick={onStopSwarm}>
                <Square aria-hidden="true" className="size-3.5" />
                Stop swarm
              </DropdownMenuItem>
              <DropdownMenuItem onClick={onFinishSwarm} variant="destructive">
                <CheckCircle2 aria-hidden="true" className="size-3.5" />
                Finish swarm
              </DropdownMenuItem>
              <DropdownMenuSeparator />
              <DropdownMenuItem onClick={onOpenLimits}>
                <SlidersHorizontal aria-hidden="true" className="size-3.5" />
                Limits
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        </>
      ) : null}

      {showExpandToggle ? (
        <Tooltip>
          <TooltipTrigger
            render={
              <Button
                aria-expanded={expanded}
                aria-label={expanded ? "Collapse swarm header" : "Expand swarm header"}
                data-testid="swarm-header-expand"
                onClick={onToggleExpanded}
                size="icon-xs"
                type="button"
                variant="quiet"
              />
            }
          >
            {expanded ? (
              <ChevronUp aria-hidden="true" className="size-3.5" />
            ) : (
              <ChevronDown aria-hidden="true" className="size-3.5" />
            )}
          </TooltipTrigger>
          <TooltipContent>{expanded ? "Collapse details" : "Show swarm details"}</TooltipContent>
        </Tooltip>
      ) : null}
    </div>
  );
}
