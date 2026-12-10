/**
 * Single-row 36 px toolbar for S11 Progress.
 * Left: horizontally scrollable member filter chips with dynamic left/right edge fades
 * only when chips actually overflow the container.
 * Right: calm summary count (`3 series · 10 captures` or `6 series · 40 captures`).
 */
import "../swarm.css";

import type { CSSProperties } from "react";

import { Tooltip, TooltipContent, TooltipTrigger, cn } from "@compozy/ui";

import { AgentAvatar } from "../../always-on-agents-shared/agent-avatar";
import { NumberTicker } from "../number-ticker";
import { useHorizontalScrollEdges } from "./hooks/use-horizontal-scroll-edges";

export interface ProgressToolbarProps {
  members: readonly string[];
  selectedMember: string | null;
  seriesCount: number;
  captureCount: number;
  onSelectMember: (memberName: string | null) => void;
  onHoverMember?: (memberName: string | null) => void;
}

function toolbarMaskStyle(canLeft: boolean, canRight: boolean): CSSProperties | undefined {
  if (canLeft && canRight) {
    return {
      maskImage:
        "linear-gradient(to right, transparent 0, black 24px, black calc(100% - 28px), transparent 100%)",
    };
  }
  if (canLeft) {
    return { maskImage: "linear-gradient(to right, transparent 0, black 24px, black 100%)" };
  }
  if (canRight) {
    return {
      maskImage: "linear-gradient(to right, black 0, black calc(100% - 28px), transparent 100%)",
    };
  }
  return undefined;
}

export function ProgressToolbar({
  members,
  selectedMember,
  seriesCount,
  captureCount,
  onSelectMember,
  onHoverMember,
}: ProgressToolbarProps) {
  const { ref, canScrollLeft, canScrollRight, onScroll } = useHorizontalScrollEdges(members.length);
  const captureWord = captureCount === 1 ? "capture" : "captures";

  return (
    <div
      className="flex h-9 shrink-0 items-center gap-2 border-b border-line bg-canvas px-3"
      data-slot="swarm-progress-toolbar"
    >
      <div
        className={cn(
          "flex min-w-0 flex-1 items-center gap-1 overflow-x-auto [scrollbar-width:none] [&::-webkit-scrollbar]:hidden",
          canScrollRight && "pr-2"
        )}
        onScroll={onScroll}
        ref={ref}
        style={toolbarMaskStyle(canScrollLeft, canScrollRight)}
      >
        <button
          aria-pressed={selectedMember === null}
          className={cn(
            "inline-flex h-6 shrink-0 items-center rounded-pill border px-2 text-micro font-medium outline-none transition-colors focus-visible:shadow-focus-ring",
            selectedMember === null
              ? "border-line-strong bg-selected text-fg-strong"
              : "border-transparent bg-surface-2 text-muted-foreground hover:text-fg"
          )}
          data-testid="progress-filter-all"
          onClick={() => onSelectMember(null)}
          type="button"
        >
          All
        </button>

        {members.map(name => {
          const active = selectedMember === name;
          return (
            <Tooltip key={name}>
              <TooltipTrigger
                render={
                  <button
                    aria-pressed={active}
                    className={cn(
                      "inline-flex h-6 max-w-36 shrink-0 items-center gap-1 rounded-pill border px-1.5 pr-2 text-micro font-medium outline-none transition-colors focus-visible:shadow-focus-ring",
                      active
                        ? "border-line-strong bg-selected text-fg-strong"
                        : "border-transparent bg-surface-2/80 text-muted-foreground hover:bg-surface-2 hover:text-fg"
                    )}
                    data-testid={`progress-filter-${name}`}
                    onBlur={() => onHoverMember?.(null)}
                    onClick={() => onSelectMember(active ? null : name)}
                    onFocus={() => onHoverMember?.(name)}
                    onMouseEnter={() => onHoverMember?.(name)}
                    onMouseLeave={() => onHoverMember?.(null)}
                    type="button"
                  />
                }
              >
                <AgentAvatar
                  appearance={{ avatar: "generated", seed: name }}
                  label={name}
                  quietIdle
                  size={16}
                  still
                />
                <span className="truncate">{name}</span>
              </TooltipTrigger>
              <TooltipContent>{name}</TooltipContent>
            </Tooltip>
          );
        })}
      </div>

      <span
        className="inline-flex shrink-0 items-baseline gap-1 text-micro text-subtle tabular-nums"
        data-testid="progress-toolbar-summary"
      >
        <NumberTicker value={seriesCount} />
        <span>series</span>
        <span aria-hidden="true">·</span>
        <NumberTicker value={captureCount} />
        <span>{captureWord}</span>
      </span>
    </div>
  );
}
