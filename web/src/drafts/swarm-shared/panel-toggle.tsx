/**
 * Session head panel toggle modeled on `SessionPanelToggle` (`_uiux.md` §S1).
 * Carries icon, name, optional count, attention glyph, chord tooltip, and optional
 * unhealthy reason. Pressed/open renders the brand glyph with no gray plate.
 */
import type { LucideIcon } from "@compozy/ui/icons";

import { Button, StateGlyph, Tooltip, TooltipContent, TooltipTrigger, cn } from "@compozy/ui";

export interface PanelToggleProps {
  icon: LucideIcon;
  name: string;
  count?: number;
  attention?: boolean;
  open: boolean;
  onToggle: () => void;
  shortcut?: string;
  unhealthyReason?: string;
  testId?: string;
}

export function PanelToggle({
  icon: Glyph,
  name,
  count = 0,
  attention = false,
  open,
  onToggle,
  shortcut,
  unhealthyReason,
  testId = "session-extension-panel-toggle",
}: PanelToggleProps) {
  const hasCount = count > 0;
  const ariaLabel = hasCount
    ? `${name}, ${count}${attention ? ", needs you" : ""}`
    : attention
      ? `${name}, needs you`
      : name;
  const tooltipText = unhealthyReason
    ? `${name} · ${unhealthyReason}`
    : shortcut
      ? `${name} · ${shortcut}`
      : name;

  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            aria-label={ariaLabel}
            aria-pressed={open}
            className={cn(
              open && "text-brand-strong hover:text-brand-strong",
              unhealthyReason && "opacity-75"
            )}
            data-attention={attention ? "true" : undefined}
            data-state={open ? "open" : "closed"}
            data-testid={testId}
            onClick={onToggle}
            size={hasCount ? "sm" : "icon-sm"}
            type="button"
            variant="quiet"
          />
        }
      >
        <Glyph aria-hidden="true" className="size-4" />
        {hasCount ? (
          <span className="text-micro tabular-nums" data-testid={`${testId}-count`}>
            {count > 99 ? "99+" : count}
          </span>
        ) : null}
        {attention ? (
          <StateGlyph
            aria-hidden="true"
            data-testid={`${testId}-attention`}
            size="sm"
            state="attention"
          />
        ) : null}
      </TooltipTrigger>
      <TooltipContent>{tooltipText}</TooltipContent>
    </Tooltip>
  );
}
