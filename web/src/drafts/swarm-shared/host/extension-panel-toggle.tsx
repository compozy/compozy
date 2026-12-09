/**
 * Generic session head toggle for any extension panel (`_uiux.md` §S1, US-019, US-028).
 * Mirrors `SessionPanelToggle` anatomy: icon, count (capped at 99+), attention glyph,
 * chord tooltip, and unhealthy tooltip reason. Open uses brand glyph with no gray plate.
 */
import type { LucideIcon } from "@compozy/ui/icons";
import { AlertCircle } from "@compozy/ui/icons";
import { useState } from "react";

import { Button, StateGlyph, Tooltip, TooltipContent, TooltipTrigger, cn } from "@compozy/ui";

export interface ExtensionPanelToggleProps {
  icon: LucideIcon;
  name: string;
  count?: number;
  attention?: boolean;
  open: boolean;
  onToggle: () => void;
  shortcut?: string;
  unhealthyReason?: string;
  /** Opens the tooltip on mount (for states inspecting the unhealthy explanation). */
  defaultTooltipOpen?: boolean;
  testId?: string;
}

export function ExtensionPanelToggle({
  icon: Glyph,
  name,
  count = 0,
  attention = false,
  open,
  onToggle,
  shortcut,
  unhealthyReason,
  defaultTooltipOpen = false,
  testId = "session-extension-panel-toggle",
}: ExtensionPanelToggleProps) {
  const [tooltipOpen, setTooltipOpen] = useState(defaultTooltipOpen);
  const hasCount = count > 0;
  const displayCount = count > 99 ? "99+" : String(count);

  const ariaLabel = unhealthyReason
    ? `${name}, unavailable: ${unhealthyReason}`
    : hasCount
      ? `${name}, ${count}${attention ? ", needs you" : ""}`
      : attention
        ? `${name}, needs you`
        : name;

  const tooltipBody = unhealthyReason ? (
    <div className="flex max-w-68 flex-col gap-0.5 whitespace-normal">
      <span className="font-medium text-fg-strong">{name}</span>
      <span className="text-micro text-muted-foreground">{unhealthyReason}</span>
    </div>
  ) : shortcut ? (
    `${name} · ${shortcut}`
  ) : (
    name
  );

  return (
    <Tooltip
      onOpenChange={next => setTooltipOpen(next)}
      open={defaultTooltipOpen ? tooltipOpen : undefined}
    >
      <TooltipTrigger
        render={
          <Button
            aria-label={ariaLabel}
            aria-pressed={open}
            className={cn(
              open && "text-brand-strong hover:text-brand-strong",
              unhealthyReason && !open && "text-muted-foreground"
            )}
            data-attention={attention ? "true" : undefined}
            data-state={open ? "open" : "closed"}
            data-testid={testId}
            data-unhealthy={unhealthyReason ? "true" : undefined}
            onClick={onToggle}
            size={hasCount || attention || unhealthyReason ? "sm" : "icon-sm"}
            type="button"
            variant="quiet"
          />
        }
      >
        <Glyph aria-hidden="true" className="size-4" />
        {hasCount ? (
          <span className="text-micro tabular-nums" data-testid={`${testId}-count`}>
            {displayCount}
          </span>
        ) : null}
        {unhealthyReason ? (
          <AlertCircle
            aria-hidden="true"
            className="size-3 shrink-0 text-destructive"
            data-testid={`${testId}-unhealthy`}
          />
        ) : attention ? (
          <StateGlyph
            aria-hidden="true"
            data-testid={`${testId}-attention`}
            size="sm"
            state="attention"
          />
        ) : null}
      </TooltipTrigger>
      <TooltipContent side="bottom">{tooltipBody}</TooltipContent>
    </Tooltip>
  );
}
