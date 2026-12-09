import { Button, cn, StateGlyph, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";
import { ChevronDown, ChevronUp } from "@compozy/ui/icons";
import { useState } from "react";

import { panelMetricValue, panelSignalTone, panelToneTextClass } from "../../lib/panel-format";
import type { PanelAction, PanelBlock, PanelMetric } from "../../types";
import { PanelActionButton, PanelActionMenu } from "./panel-action-button";
import { usePanelBlockHost } from "./panel-block-context";

const NO_ACTIONS: readonly PanelAction[] = [];
const NO_METRICS: readonly PanelMetric[] = [];

function stateGlyph(tone: string | undefined) {
  const signal = panelSignalTone(tone);
  if (signal === "attention") return "attention";
  if (signal === "danger") return "failed";
  return "running";
}

function stateWordClass(tone: string | undefined): string {
  return panelSignalTone(tone) === "neutral" ? "text-muted-foreground" : panelToneTextClass(tone);
}

/** The header's state word with its glyph. Draws nothing without a word. */
function HeaderStateWord({ state }: { state: PanelBlock["state"] }) {
  if (!state?.word) return null;
  const glyph = stateGlyph(state.tone);
  return (
    <span
      className={cn(
        "inline-flex shrink-0 items-center gap-1.5 text-micro",
        stateWordClass(state.tone)
      )}
    >
      <StateGlyph size="sm" state={glyph} still={glyph !== "running"} />
      <span className="font-medium">{state.word}</span>
    </span>
  );
}

/** Expands or collapses a condensed header in place. */
function HeaderExpandToggle({ expanded, onToggle }: { expanded: boolean; onToggle: () => void }) {
  const label = expanded ? "Collapse summary" : "Show summary";
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            aria-expanded={expanded}
            aria-label={label}
            onClick={onToggle}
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
      <TooltipContent>{label}</TooltipContent>
    </Tooltip>
  );
}

/** Condensed headers fold every action into the menu. Full headers show actions inline. */
function HeaderControls({
  block,
  condensed,
  expandToggle,
}: {
  block: PanelBlock;
  condensed: boolean;
  expandToggle: { expanded: boolean; onToggle: () => void } | null;
}) {
  const actions = block.actions ?? NO_ACTIONS;
  const menu = block.menu ?? NO_ACTIONS;
  return (
    <div className="flex shrink-0 items-center gap-1">
      {condensed
        ? null
        : actions.map(action => <PanelActionButton action={action} key={action.id} />)}
      <PanelActionMenu iconOnly items={condensed ? [...actions, ...menu] : menu} label="More" />
      {expandToggle ? (
        <HeaderExpandToggle expanded={expandToggle.expanded} onToggle={expandToggle.onToggle} />
      ) : null}
    </div>
  );
}

function HeaderMetrics({ metrics }: { metrics: readonly PanelMetric[] }) {
  if (metrics.length === 0) return null;
  return (
    <dl className="m-0 flex flex-wrap items-center gap-x-4 gap-y-1">
      {metrics.map(metric => (
        <div
          className="flex items-baseline gap-1.5 text-micro tabular-nums"
          key={metric.label}
          title={metric.hint}
        >
          <dt className="text-subtle">{metric.label}</dt>
          <dd className="m-0 font-medium text-fg-strong">{panelMetricValue(metric.value)}</dd>
        </div>
      ))}
    </dl>
  );
}

/**
 * `header`: title, state word, metrics and controls. Off the first tab it condenses to one
 * 44 px row that expands in place.
 */
export function HeaderBlock({ block }: { block: PanelBlock }) {
  const { headerCondensed } = usePanelBlockHost();
  const [expanded, setExpanded] = useState(false);
  const condensed = headerCondensed && !expanded;

  const topRow = (
    <div className={cn("flex items-center gap-2", condensed ? "h-11 px-4" : "min-h-7")}>
      <div className="flex min-w-0 flex-1 items-center gap-2">
        <h2 className="m-0 min-w-0 truncate text-item-title font-semibold tracking-tight text-fg-strong">
          {block.title}
        </h2>
        <HeaderStateWord state={block.state} />
      </div>
      <HeaderControls
        block={block}
        condensed={condensed}
        expandToggle={
          headerCondensed ? { expanded, onToggle: () => setExpanded(previous => !previous) } : null
        }
      />
    </div>
  );

  if (condensed) {
    return (
      <header data-density="condensed" data-slot="panel-header-block">
        {topRow}
      </header>
    );
  }
  return (
    <header
      className="flex flex-col gap-1.5 px-4 py-2.5"
      data-density="full"
      data-slot="panel-header-block"
    >
      {topRow}
      {block.subtitle ? (
        <p className="m-0 truncate text-meta text-muted-foreground" title={block.subtitle}>
          {block.subtitle}
        </p>
      ) : null}
      <HeaderMetrics metrics={block.metrics ?? NO_METRICS} />
    </header>
  );
}
