/**
 * `header` block renderer (`_dx.md` §Block catalog (v1)).
 * Supports `full` density (title + state + icon controls, subtitle, inline metrics) and
 * `condensed` density (single 44 px row with in-place expand chevron).
 * Title gets the row; actions render as icon buttons with tooltips so the title never cuts.
 */
import { AlertCircle, ChevronDown, ChevronUp, Play, RotateCcw, Upload } from "@compozy/ui/icons";
import { useState } from "react";

import {
  Button,
  ConfirmDialog,
  Skeleton,
  StateGlyph,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  cn,
  toast,
} from "@compozy/ui";

import { NumberTicker } from "../number-ticker";
import { MenuBlock } from "./action-block";
import type { CatalogAction, CatalogMetric, CatalogTone } from "./catalog-types";

export type HeaderDensity = "full" | "condensed";

export interface HeaderBlockProps {
  title: string;
  subtitle?: string;
  density?: HeaderDensity;
  state: {
    word: string;
    tone: CatalogTone;
    glyph?: "running" | "idle" | "attention" | "failed" | "done" | "stopped";
  };
  metrics: readonly CatalogMetric[];
  actions: readonly CatalogAction[];
  menu: readonly CatalogAction[];
  loading?: boolean;
  error?: string;
  onRetry?: () => void;
  onRunAction?: (action: CatalogAction) => void;
}

function defaultGlyphForTone(tone: CatalogTone): "running" | "attention" | "failed" {
  if (tone === "attn") return "attention";
  if (tone === "destructive") return "failed";
  return "running";
}

function stateWordToneClass(tone: CatalogTone): string {
  if (tone === "attn") return "text-attn";
  if (tone === "destructive") return "text-destructive";
  return "text-muted-foreground";
}

function iconForHeaderAction(action: CatalogAction, index: number) {
  const lower = action.label.toLowerCase();
  if (lower.includes("re-run") || lower.includes("retry") || lower.includes("refresh")) {
    return <RotateCcw aria-hidden="true" className="size-3.5" />;
  }
  if (lower.includes("submit") || lower.includes("publish") || lower.includes("upload")) {
    return <Upload aria-hidden="true" className="size-3.5" />;
  }
  return index === 0 ? (
    <RotateCcw aria-hidden="true" className="size-3.5" />
  ) : (
    <Play aria-hidden="true" className="size-3.5" />
  );
}

function HeaderIconAction({
  action,
  index,
  onRun,
}: {
  action: CatalogAction;
  index: number;
  onRun?: (action: CatalogAction) => void;
}) {
  const [confirmOpen, setConfirmOpen] = useState(false);

  const run = () => {
    onRun?.(action);
    toast.message(`Ran ${action.label} (${action.tool})`);
  };

  return (
    <>
      <Tooltip>
        <TooltipTrigger
          render={
            <Button
              aria-label={action.label}
              disabled={Boolean(action.disabledReason) || Boolean(action.inFlight)}
              onClick={() => (action.confirm ? setConfirmOpen(true) : run())}
              size="icon-xs"
              type="button"
              variant="quiet"
            />
          }
        >
          {iconForHeaderAction(action, index)}
        </TooltipTrigger>
        <TooltipContent>{action.label}</TooltipContent>
      </Tooltip>
      {action.confirm ? (
        <ConfirmDialog
          cancelLabel="Cancel"
          confirmLabel={action.confirm.actionLabel}
          description={action.confirm.body}
          onConfirm={() => {
            setConfirmOpen(false);
            run();
          }}
          onOpenChange={setConfirmOpen}
          open={confirmOpen}
          title={action.confirm.title}
          tone={action.tone === "destructive" ? "destructive" : "neutral"}
        />
      ) : null}
    </>
  );
}

function metricToneClass(tone: CatalogMetric["tone"]): string {
  if (tone === "warning") return "text-attn";
  if (tone === "destructive") return "text-destructive";
  return "text-fg-strong";
}

function HeaderLoadingState() {
  return (
    <div
      aria-busy="true"
      className="flex h-11 items-center justify-between gap-2 px-4"
      data-slot="catalog-header-block"
    >
      <Skeleton className="h-4 w-40" />
      <Skeleton className="h-5 w-20" />
    </div>
  );
}

function HeaderErrorState({ error, onRetry }: { error: string; onRetry?: () => void }) {
  return (
    <div
      className="flex items-center justify-between gap-3 px-4 py-2.5 text-small-body text-destructive"
      data-slot="catalog-header-block"
      role="alert"
    >
      <span className="flex min-w-0 items-center gap-2">
        <AlertCircle aria-hidden="true" className="size-4 shrink-0" />
        <span className="min-w-0 flex-1">{error}</span>
      </span>
      {onRetry ? (
        <Button onClick={onRetry} size="xs" type="button" variant="secondary">
          <RotateCcw aria-hidden="true" className="size-3" />
          Retry
        </Button>
      ) : null}
    </div>
  );
}

function HeaderStateWord({
  state,
  elapsed,
}: {
  state: HeaderBlockProps["state"];
  elapsed?: string;
}) {
  const glyph = state.glyph ?? defaultGlyphForTone(state.tone);
  return (
    <span
      className={cn(
        "inline-flex shrink-0 items-center gap-1.5 text-micro tabular-nums",
        stateWordToneClass(state.tone)
      )}
    >
      <StateGlyph size="sm" state={glyph} still={glyph !== "running"} />
      <span className="font-medium">{state.word}</span>
      {elapsed ? (
        <>
          <span aria-hidden="true" className="text-subtle">
            ·
          </span>
          <span className="text-subtle">{elapsed}</span>
        </>
      ) : null}
    </span>
  );
}

function HeaderExpandToggle({ expanded, onToggle }: { expanded: boolean; onToggle: () => void }) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            aria-expanded={expanded}
            aria-label={expanded ? "Collapse release summary" : "Expand release summary"}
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
      <TooltipContent>{expanded ? "Collapse summary" : "Show summary"}</TooltipContent>
    </Tooltip>
  );
}

function HeaderTopRow({
  title,
  state,
  elapsed,
  condensed,
  actions,
  menu,
  onRunAction,
  toggle,
}: Pick<HeaderBlockProps, "title" | "state" | "actions" | "menu" | "onRunAction"> & {
  elapsed?: string;
  condensed: boolean;
  /** Present only for the condensed density, which can expand to the full summary. */
  toggle?: { expanded: boolean; onToggle: () => void };
}) {
  return (
    <div className={cn("flex items-center gap-2", condensed ? "h-11 px-4" : "h-7")}>
      <div className="flex min-w-0 flex-1 items-center gap-2">
        <h1 className="m-0 flex min-w-0 text-item-title font-semibold tracking-tight text-fg-strong">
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
        </h1>
        <HeaderStateWord elapsed={elapsed} state={state} />
      </div>

      <div className="flex shrink-0 items-center gap-0.5">
        {actions.map((action, idx) => (
          <HeaderIconAction action={action} index={idx} key={action.id} onRun={onRunAction} />
        ))}
        {menu.length > 0 ? (
          <MenuBlock iconOnly items={menu} label="More release controls" onRun={onRunAction} />
        ) : null}
        {toggle ? (
          <HeaderExpandToggle expanded={toggle.expanded} onToggle={toggle.onToggle} />
        ) : null}
      </div>
    </div>
  );
}

function HeaderMetricValue({ metric }: { metric: CatalogMetric }) {
  if (metric.numericValue === undefined) return metric.value;
  return (
    <>
      <NumberTicker value={metric.numericValue} />
      {metric.suffix ? <span className="text-subtle">{metric.suffix}</span> : null}
    </>
  );
}

function HeaderMetric({ metric }: { metric: CatalogMetric }) {
  const inner = (
    <div className="flex items-baseline gap-1.5 text-micro tabular-nums">
      <dt className="text-subtle">{metric.label}</dt>
      <dd className={cn("m-0 font-medium", metricToneClass(metric.tone))}>
        <HeaderMetricValue metric={metric} />
      </dd>
    </div>
  );
  if (!metric.hint) return <div>{inner}</div>;
  return (
    <Tooltip>
      <TooltipTrigger render={<div className="cursor-default" />}>{inner}</TooltipTrigger>
      <TooltipContent>{metric.hint}</TooltipContent>
    </Tooltip>
  );
}

function HeaderMetrics({ metrics }: { metrics: readonly CatalogMetric[] }) {
  if (metrics.length === 0) return null;
  return (
    <dl className="m-0 flex flex-wrap items-center gap-x-4 gap-y-1 pt-0.5">
      {metrics.map(metric => (
        <HeaderMetric key={metric.id} metric={metric} />
      ))}
    </dl>
  );
}

/** Condensed density shows one row until the operator expands the full summary. */
function HeaderContent({
  density,
  subtitle,
  metrics,
  ...rowProps
}: Omit<HeaderBlockProps, "loading" | "error" | "onRetry" | "density"> & {
  density: HeaderDensity;
}) {
  const [expanded, setExpanded] = useState(false);
  const condensable = density === "condensed";
  const isCondensed = condensable && !expanded;
  const elapsedMetric = metrics.find(m => m.label.toLowerCase().includes("elapsed"));
  const toggle = condensable ? { expanded, onToggle: () => setExpanded(prev => !prev) } : undefined;

  const topRow = (
    <HeaderTopRow
      {...rowProps}
      condensed={isCondensed}
      elapsed={isCondensed ? elapsedMetric?.value : undefined}
      toggle={toggle}
    />
  );

  if (isCondensed) {
    return (
      <header className="bg-canvas" data-density="condensed" data-slot="catalog-header-block">
        {topRow}
      </header>
    );
  }

  return (
    <header
      className="flex flex-col gap-1.5 bg-canvas px-4 py-2.5"
      data-density="full"
      data-slot="catalog-header-block"
    >
      {topRow}
      {subtitle ? (
        <p className="m-0 truncate text-meta text-muted-foreground" title={subtitle}>
          {subtitle}
        </p>
      ) : null}
      <HeaderMetrics metrics={metrics} />
    </header>
  );
}

export function HeaderBlock({
  density = "full",
  loading = false,
  error,
  onRetry,
  ...props
}: HeaderBlockProps) {
  if (loading) return <HeaderLoadingState />;
  if (error) return <HeaderErrorState error={error} onRetry={onRetry} />;
  return <HeaderContent {...props} density={density} />;
}
