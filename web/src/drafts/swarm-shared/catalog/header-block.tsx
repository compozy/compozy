/**
 * `header` block renderer (`_dx.md` §Block catalog (v1)).
 * Supports `full` density (title + state + icon controls, subtitle, inline metrics) and
 * `condensed` density (single 44 px row with in-place expand chevron).
 * Title gets the row; actions render as icon buttons with tooltips so the title never cuts.
 */
import {
  AlertCircle,
  ChevronDown,
  ChevronUp,
  Play,
  RotateCcw,
  Upload,
} from "@compozy/ui/icons";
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
    toast(`Ran ${action.label} (${action.tool})`);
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

export function HeaderBlock({
  title,
  subtitle,
  density = "full",
  state,
  metrics,
  actions,
  menu,
  loading = false,
  error,
  onRetry,
  onRunAction,
}: HeaderBlockProps) {
  const [expanded, setExpanded] = useState(false);

  if (loading) {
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

  if (error) {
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

  const glyph = state.glyph ?? defaultGlyphForTone(state.tone);
  const isCondensed = density === "condensed" && !expanded;
  const elapsedMetric = metrics.find(m => m.label.toLowerCase().includes("elapsed"));

  const topRow = (
    <div className={cn("flex items-center gap-2", isCondensed ? "h-11 px-4" : "h-7")}>
      <div className="flex min-w-0 flex-1 items-center gap-2">
        <Tooltip>
          <TooltipTrigger
            render={
              <h1
                className="m-0 min-w-0 truncate text-item-title font-semibold tracking-tight text-fg-strong focus-visible:shadow-focus-ring focus-visible:outline-none"
                tabIndex={0}
              />
            }
          >
            {title}
          </TooltipTrigger>
          <TooltipContent>{title}</TooltipContent>
        </Tooltip>
        <span
          className={cn(
            "inline-flex shrink-0 items-center gap-1.5 text-micro tabular-nums",
            stateWordToneClass(state.tone)
          )}
        >
          <StateGlyph size="sm" state={glyph} still={glyph !== "running"} />
          <span className="font-medium">{state.word}</span>
          {isCondensed && elapsedMetric ? (
            <>
              <span aria-hidden="true" className="text-subtle">
                ·
              </span>
              <span className="text-subtle">{elapsedMetric.value}</span>
            </>
          ) : null}
        </span>
      </div>

      <div className="flex shrink-0 items-center gap-0.5">
        {actions.map((action, idx) => (
          <HeaderIconAction action={action} index={idx} key={action.id} onRun={onRunAction} />
        ))}
        {menu.length > 0 ? (
          <MenuBlock iconOnly items={menu} label="More release controls" onRun={onRunAction} />
        ) : null}
        {density === "condensed" ? (
          <Tooltip>
            <TooltipTrigger
              render={
                <Button
                  aria-expanded={expanded}
                  aria-label={expanded ? "Collapse release summary" : "Expand release summary"}
                  onClick={() => setExpanded(prev => !prev)}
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
        ) : null}
      </div>
    </div>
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

      {metrics.length > 0 ? (
        <dl className="m-0 flex flex-wrap items-center gap-x-4 gap-y-1 pt-0.5">
          {metrics.map(metric => {
            const inner = (
              <div className="flex items-baseline gap-1.5 text-micro tabular-nums">
                <dt className="text-subtle">{metric.label}</dt>
                <dd
                  className={cn(
                    "m-0 font-medium",
                    metric.tone === "warning"
                      ? "text-attn"
                      : metric.tone === "destructive"
                        ? "text-destructive"
                        : "text-fg-strong"
                  )}
                >
                  {metric.numericValue !== undefined ? (
                    <>
                      <NumberTicker value={metric.numericValue} />
                      {metric.suffix ? <span className="text-subtle">{metric.suffix}</span> : null}
                    </>
                  ) : (
                    metric.value
                  )}
                </dd>
              </div>
            );

            if (!metric.hint) return <div key={metric.id}>{inner}</div>;
            return (
              <Tooltip key={metric.id}>
                <TooltipTrigger render={<div className="cursor-default" tabIndex={0} />}>
                  {inner}
                </TooltipTrigger>
                <TooltipContent>{metric.hint}</TooltipContent>
              </Tooltip>
            );
          })}
        </dl>
      ) : null}
    </header>
  );
}
