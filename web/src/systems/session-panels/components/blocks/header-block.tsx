import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  cn,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  ScrollArea,
  StateGlyph,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";
import { Check, ChevronDown, ChevronUp } from "@compozy/ui/icons";
import { Fragment, use, useState } from "react";

import { panelKeyedEntries } from "../../lib/panel-keys";
import { panelMetricValue, panelSignalTone } from "../../lib/panel-format";
import type { PanelAction, PanelBlock, PanelMetric } from "../../types";
import { WorkProgressContext, WorkViewsContext } from "../overview/work-views";
import { PanelActionButton, PanelActionMenu } from "./panel-action-button";
import { usePanelBlockHost } from "../../hooks/use-panel-block-host";
import { PanelBlockDialog } from "./panel-block-dialog";

const NO_ACTIONS: readonly PanelAction[] = [];
const NO_METRICS: readonly PanelMetric[] = [];

function stateGlyph(tone: string | undefined) {
  if (tone === "success") return "done";
  if (tone === "idle") return "idle";
  const signal = panelSignalTone(tone);
  if (signal === "attention") return "attention";
  if (signal === "danger") return "failed";
  return "running";
}

function stateWordClass(tone: string | undefined): string {
  return panelSignalTone(tone) === "danger" ? "font-medium text-destructive" : "text-fg-2";
}

/** The leading state glyph before the title. Draws nothing without a state word. */
function HeaderGlyph({ state }: { state: PanelBlock["state"] }) {
  if (!state?.word) return null;
  const glyph = stateGlyph(state.tone);
  return (
    <StateGlyph
      aria-hidden="true"
      className="shrink-0"
      size="sm"
      state={glyph}
      still={glyph !== "running"}
    />
  );
}

/** The header's state word. Draws nothing without a word. */
function HeaderStateWord({ state }: { state: PanelBlock["state"] }) {
  const workViews = use(WorkViewsContext);
  if (!state?.word) return null;
  if (!workViews)
    return <span className={cn("shrink-0", stateWordClass(state.tone))}>{state.word}</span>;
  const glyph = stateGlyph(state.tone);
  return (
    <span
      title={state.word}
      className={cn(
        "min-w-0 truncate text-meta font-medium",
        glyph === "running" && "text-brand-strong",
        glyph === "done" && "text-success",
        glyph === "failed" && "text-destructive",
        glyph === "attention" && "text-warning",
        glyph === "idle" && "text-muted-foreground"
      )}
    >
      {state.word}
    </span>
  );
}

/** The longest finished summary that still reads as one meta-row fact. */
const INLINE_SUMMARY_LIMIT = 80;

function isLongSummary(subtitle: string | undefined): boolean {
  return Boolean(subtitle && (subtitle.includes("\n") || subtitle.length > INLINE_SUMMARY_LIMIT));
}

/**
 * The meta row under the title: `<state word> · <subtitle>` on one line. A finished header
 * with a long or multi-line summary keeps it as its own scrolling paragraph below the word.
 */
function HeaderMeta({ block }: { block: PanelBlock }) {
  const summary = block.state?.tone === "success" && isLongSummary(block.subtitle);
  const inline = block.subtitle && !summary ? block.subtitle : undefined;
  const hasWord = Boolean(block.state?.word);
  return (
    <>
      {hasWord || inline ? (
        <div className="flex min-w-0 items-center gap-x-2 text-meta text-muted-foreground tabular-nums">
          <HeaderStateWord state={block.state} />
          {hasWord && inline ? (
            <span aria-hidden="true" className="text-faint">
              ·
            </span>
          ) : null}
          {inline ? (
            <span className="min-w-0 truncate" title={inline}>
              {inline}
            </span>
          ) : null}
        </div>
      ) : null}
      {summary && block.subtitle ? (
        <ScrollArea
          className="min-w-0 rounded-xs"
          viewportClassName="h-auto max-h-24 focus-visible:shadow-focus-inset"
        >
          <p
            className="m-0 text-meta wrap-anywhere whitespace-pre-wrap text-muted-foreground"
            title={block.subtitle}
          >
            {block.subtitle}
          </p>
        </ScrollArea>
      ) : null}
    </>
  );
}

/** Expands or collapses a condensed header in place. */
function HeaderExpandToggle({
  expanded,
  onToggle,
  label: override,
}: {
  expanded: boolean;
  onToggle: () => void;
  label?: string;
}) {
  const locale = useLocale();
  const label =
    override ??
    (expanded ? m.panels_collapse_summary({}, { locale }) : m.panels_show_summary({}, { locale }));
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
  const locale = useLocale();

  const [formId, setFormId] = useState<string>();
  const forms = block.blocks?.filter(child => child.type === "form" && child.id) ?? [];
  const selectedForm = forms.find(form => form.id === formId);
  const formEntries =
    forms.length > 0 ? <HeaderFormEntries forms={forms} onSelect={setFormId} /> : undefined;
  const actions = block.actions ?? NO_ACTIONS;
  const menu = block.menu ?? NO_ACTIONS;
  return (
    <div className="flex shrink-0 items-center gap-1">
      {condensed
        ? null
        : actions.map(action => <PanelActionButton action={action} key={action.id} />)}
      <PanelActionMenu
        iconOnly
        items={condensed ? [...actions, ...menu] : menu}
        label={m.panels_more({}, { locale })}
        trailing={formEntries}
      />
      {selectedForm ? (
        <PanelBlockDialog block={selectedForm} onClose={() => setFormId(undefined)} />
      ) : null}
      {expandToggle ? (
        <HeaderExpandToggle expanded={expandToggle.expanded} onToggle={expandToggle.onToggle} />
      ) : null}
    </div>
  );
}

function HeaderMetrics({ metrics }: { metrics: readonly PanelMetric[] }) {
  const locale = useLocale();
  const workViews = use(WorkViewsContext);
  if (metrics.length === 0) return null;
  if (workViews) {
    return (
      <dl className="m-0 flex flex-wrap gap-y-2 py-0.5">
        {metrics.map(metric => (
          <div
            className="flex min-w-0 flex-1 flex-col-reverse gap-1 border-s border-line-soft px-2 first:border-s-0 first:ps-0 last:pe-0 @min-[30rem]/work-panel:px-4 @min-[36rem]/work-panel:flex-row-reverse @min-[36rem]/work-panel:items-baseline @min-[36rem]/work-panel:justify-end @min-[36rem]/work-panel:gap-2"
            key={metric.label}
            title={metric.hint}
          >
            <dt className="text-micro text-muted-foreground [overflow-wrap:anywhere] @min-[26rem]/work-panel:text-meta">
              {metric.label}
            </dt>
            <dd className="m-0 text-kpi-value font-semibold text-fg-strong tabular-nums [overflow-wrap:anywhere]">
              {panelMetricValue(metric.value, locale)}
            </dd>
          </div>
        ))}
      </dl>
    );
  }
  return (
    <dl className="m-0 flex flex-wrap items-center gap-x-4 gap-y-1">
      {metrics.map(metric => (
        <div
          className="flex items-baseline gap-1.5 text-micro tabular-nums"
          key={metric.label}
          title={metric.hint}
        >
          <dt className="text-subtle">{metric.label}</dt>
          <dd className="m-0 font-medium text-fg-strong">
            {panelMetricValue(metric.value, locale)}
          </dd>
        </div>
      ))}
    </dl>
  );
}

/** Keep even a long objective accessible at narrow widths, without burying the tab list. */
function WorkMeta({ block }: { block: PanelBlock }) {
  const locale = useLocale();

  const [expanded, setExpanded] = useState(false);
  const [overflowing, setOverflowing] = useState(false);

  // Measure the clamped paragraph, since a resize can change how many lines fit.
  const observeText = (node: HTMLParagraphElement | null) => {
    if (!node || expanded) return;
    const measure = () => setOverflowing(node.scrollHeight > node.clientHeight + 1);
    measure();
    if (typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(measure);
    observer.observe(node);
    return () => observer.disconnect();
  };
  return (
    <div className="flex min-w-0 items-start gap-2">
      <div
        className={cn(
          "flex min-w-0 flex-1 items-start gap-2 text-meta leading-relaxed",
          (expanded || (block.state?.word?.length ?? 0) > 16) && "flex-col gap-1"
        )}
      >
        {block.state?.word ? (
          <span className="inline-flex min-h-5 max-w-full shrink-0 items-center gap-1.5">
            <HeaderGlyph state={block.state} />
            <HeaderStateWord state={block.state} />
          </span>
        ) : null}
        {block.subtitle ? (
          <p
            className={cn(
              "m-0 min-w-0 whitespace-pre-wrap text-muted-foreground [overflow-wrap:anywhere]",
              !expanded && "line-clamp-2"
            )}
            ref={observeText}
          >
            {block.subtitle}
          </p>
        ) : null}
      </div>
      {expanded || overflowing ? (
        <HeaderExpandToggle
          label={
            expanded ? m.panels_show_less({}, { locale }) : m.panels_show_full_text({}, { locale })
          }
          expanded={expanded}
          onToggle={() => setExpanded(previous => !previous)}
        />
      ) : null}
    </div>
  );
}

/**
 * `header`: a leading state glyph and the title, the `<state word> · <subtitle>` meta row,
 * metrics and controls. Off the first tab it condenses to one 44 px row that expands in place.
 */
export function HeaderBlock({ block }: { block: PanelBlock }) {
  const { headerCondensed, renderBlocks } = usePanelBlockHost();
  const [expanded, setExpanded] = useState(false);
  const condensed = headerCondensed && !expanded;
  const workViews = use(WorkViewsContext);
  const details = block.blocks?.filter(child => child.type !== "form");

  const topRow = (
    <div className={cn("flex items-center gap-2", condensed ? "h-11 px-4" : "min-h-7")}>
      <div className="flex min-w-0 flex-1 items-center gap-2">
        {!workViews || condensed ? <HeaderGlyph state={block.state} /> : null}
        <HeaderTitle block={block} />
        {condensed ? (
          <span className={cn("text-micro", workViews && "flex min-w-0 max-w-1/2")}>
            <HeaderStateWord state={block.state} />
          </span>
        ) : null}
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
      className={cn(
        "flex flex-col gap-1.5 px-4 py-2.5",
        workViews && "gap-1.5 py-2 @min-[30rem]/work-panel:px-6"
      )}
      data-density="full"
      data-slot="panel-header-block"
    >
      {topRow}
      {workViews ? <WorkMeta key={block.subtitle} block={block} /> : <HeaderMeta block={block} />}
      <HeaderMetrics metrics={block.metrics ?? NO_METRICS} />
      {workViews && details?.length ? (
        <WorkProgressContext value="usage">
          <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 text-meta tabular-nums [&_[data-slot=panel-text-block]>span]:text-meta [&_[data-slot=panel-text-block]>span]:text-muted-foreground [&_button]:text-warning">
            {renderBlocks(details)}
          </div>
        </WorkProgressContext>
      ) : (
        renderBlocks(details)
      )}
    </header>
  );
}

function HeaderTitle({ block }: { block: PanelBlock }) {
  const locale = useLocale();

  const { sendEvent } = usePanelBlockHost();
  const workViews = use(WorkViewsContext);
  const title = (
    <span
      className={cn(
        "min-w-0 truncate text-item-title font-medium text-fg-strong",
        workViews && "text-compact-h1 font-semibold @min-[30rem]/work-panel:text-detail-h1"
      )}
      title={block.title}
    >
      {block.title}
    </span>
  );
  if (!sendEvent || !block.filters?.length) {
    return <h2 className="m-0 min-w-0 truncate">{title}</h2>;
  }
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label={m.panels_title_history(
          { title: block.title ?? m.panels_panel({}, { locale }) },
          { locale }
        )}
        data-panel-history-trigger=""
        render={
          <Button
            className={cn("min-w-0 justify-start", workViews && "-ms-1 px-1")}
            size="xs"
            variant="quiet"
          />
        }
      >
        {title}
        <ChevronDown aria-hidden="true" className="size-3 shrink-0" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start">
        {block.filters.map(option => (
          <DropdownMenuItem
            aria-current={block.id === option.id ? "true" : undefined}
            key={option.id}
            onClick={() => sendEvent("filter", ["history", option.id])}
          >
            <span className="flex-1">{option.label}</span>
            {block.id === option.id ? <Check aria-hidden="true" className="size-3.5" /> : null}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function HeaderFormEntries({
  forms,
  onSelect,
}: {
  forms: readonly PanelBlock[];
  onSelect: (id: string | undefined) => void;
}) {
  return panelKeyedEntries(forms, form => form.id ?? `title:${form.title ?? ""}`).map(
    ({ entry: form, key }, index) => (
      <Fragment key={key}>
        {index > 0 &&
        panelSignalTone(forms[index - 1]?.tone) === "danger" &&
        panelSignalTone(form.tone) !== "danger" ? (
          <DropdownMenuSeparator />
        ) : null}
        <DropdownMenuItem
          className={cn(panelSignalTone(form.tone) === "danger" && "text-destructive")}
          onClick={() => onSelect(form.id)}
        >
          {form.title}
        </DropdownMenuItem>
      </Fragment>
    )
  );
}
