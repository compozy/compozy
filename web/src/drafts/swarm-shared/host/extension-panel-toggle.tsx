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

function toggleAriaLabel({
  name,
  count,
  attention,
  unhealthyReason,
}: {
  name: string;
  count: number;
  attention: boolean;
  unhealthyReason?: string;
}): string {
  if (unhealthyReason) return `${name}, unavailable: ${unhealthyReason}`;
  const needsYou = attention ? ", needs you" : "";
  if (count > 0) return `${name}, ${count}${needsYou}`;
  return `${name}${needsYou}`;
}

/** Unhealthy panels explain the reason; healthy panels show the name and chord. */
function ToggleTooltipBody({
  name,
  shortcut,
  unhealthyReason,
}: {
  name: string;
  shortcut?: string;
  unhealthyReason?: string;
}) {
  if (unhealthyReason) {
    return (
      <div className="flex max-w-68 flex-col gap-0.5 whitespace-normal">
        <span className="font-medium text-fg-strong">{name}</span>
        <span className="text-micro text-muted-foreground">{unhealthyReason}</span>
      </div>
    );
  }
  return shortcut ? `${name} · ${shortcut}` : name;
}

/** Unhealthy beats attention: an unavailable panel shows the alert mark only. */
function ToggleStatusMark({
  testId,
  attention,
  unhealthy,
}: {
  testId: string;
  attention: boolean;
  unhealthy: boolean;
}) {
  if (unhealthy) {
    return (
      <AlertCircle
        aria-hidden="true"
        className="size-3 shrink-0 text-destructive"
        data-testid={`${testId}-unhealthy`}
      />
    );
  }
  if (!attention) return null;
  return (
    <StateGlyph
      aria-hidden="true"
      data-testid={`${testId}-attention`}
      size="sm"
      state="attention"
    />
  );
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
  const unhealthy = Boolean(unhealthyReason);

  return (
    <Tooltip
      onOpenChange={next => setTooltipOpen(next)}
      open={defaultTooltipOpen ? tooltipOpen : undefined}
    >
      <TooltipTrigger
        render={
          <Button
            aria-label={toggleAriaLabel({ name, count, attention, unhealthyReason })}
            aria-pressed={open}
            className={cn(
              open && "text-brand-strong hover:text-brand-strong",
              unhealthy && !open && "text-muted-foreground"
            )}
            data-attention={attention ? "true" : undefined}
            data-state={open ? "open" : "closed"}
            data-testid={testId}
            data-unhealthy={unhealthy ? "true" : undefined}
            onClick={onToggle}
            size={hasCount || attention || unhealthy ? "sm" : "icon-sm"}
            type="button"
            variant="quiet"
          />
        }
      >
        <Glyph aria-hidden="true" className="size-4" />
        {hasCount ? (
          <span className="text-micro tabular-nums" data-testid={`${testId}-count`}>
            {count > 99 ? "99+" : String(count)}
          </span>
        ) : null}
        <ToggleStatusMark attention={attention} testId={testId} unhealthy={unhealthy} />
      </TooltipTrigger>
      <TooltipContent side="bottom">
        <ToggleTooltipBody name={name} shortcut={shortcut} unhealthyReason={unhealthyReason} />
      </TooltipContent>
    </Tooltip>
  );
}
