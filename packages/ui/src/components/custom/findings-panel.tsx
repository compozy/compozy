"use client";
import { localizedLabel } from "../../lib/localized-label";
import type { Locale } from "@compozy/i18n";

import * as m from "@compozy/i18n/messages/ui_controls";
import { useLocale } from "@compozy/i18n/react";
import { useState, type ReactNode } from "react";

import { cn } from "../../lib/utils";
import { Disclosure } from "./disclosure";
import { FindingActorRow, FindingItemRow } from "./findings-panel-parts";
import {
  agreementCount,
  firstOpenBlockerId,
  type FindingRecord,
  type FindingsActor,
  type FindingsSeverityFilter,
} from "./findings-panel-model";
import { useFindingsFilter } from "./hooks/use-findings-filter";
import { useRovingRows } from "./hooks/use-roving-rows";
import { PillGroup } from "./pill-group";

export type {
  FindingDisposition,
  FindingRecord,
  FindingsActor,
  FindingsActorStatus,
  FindingSeverity,
} from "./findings-panel-model";

export interface FindingsPanelProps {
  /** Optional sentence-case heading above the panel. */
  title?: string;
  /** Optional accessory beside the title (for example a `HelpTip`). */
  headerAccessory?: ReactNode;
  actors: readonly FindingsActor[];
  findings: readonly FindingRecord[];
  defaultActorId?: string | null;
  defaultExpandedId?: string | null;
  defaultAgreedOnly?: boolean;
  /** Max findings shown before collapsing the rest behind a `Disclosure` (default 5). */
  maxVisible?: number;
  emptyMessage?: string;
  className?: string;
}

function severityItems(
  locale: Locale
): readonly { value: FindingsSeverityFilter; label: string }[] {
  return [
    { value: "all", label: m.ui_controls_all_2({}, { locale }) },
    { value: "blocker", label: m.ui_controls_must_fix({}, { locale }) },
    { value: "nit", label: m.ui_controls_suggestions({}, { locale }) },
    { value: "deferred", label: m.ui_controls_later({}, { locale }) },
  ];
}

/** The disclosure label for findings past the first rows, singular for one. */
function moreFindingsLabel(count: number, locale: Locale): string {
  return count === 1
    ? m.ui_controls_show_1_more_finding({}, { locale })
    : m.ui_controls_show_more_findings({ count: count.toLocaleString(locale) }, { locale });
}

/**
 * Multi-actor agreement strip and expandable findings feed ported from AffectUI
 * `agent-consensus-clean.tsx` and `agent-findings-clean.tsx`. Keeps rows calm and plain,
 * flags independent agreement inline, and folds long lists behind a `Disclosure`.
 * Read-only: controls only filter, expand and collapse.
 */
export function FindingsPanel({
  title: providedTitle,
  headerAccessory,
  actors,
  findings,
  defaultActorId = null,
  defaultExpandedId = null,
  defaultAgreedOnly = false,
  maxVisible = 5,
  emptyMessage: providedEmptyMessage,
  className,
}: FindingsPanelProps) {
  const locale = useLocale();
  const title = localizedLabel(providedTitle, m.ui_controls_reviewers_findings, locale);
  const emptyMessage = localizedLabel(
    providedEmptyMessage,
    m.ui_controls_no_review_findings_logged_yet,
    locale
  );
  const filter = useFindingsFilter({ findings, defaultActorId, defaultAgreedOnly });
  const [expandedId, setExpandedId] = useState<string | null>(defaultExpandedId);
  const visible = filter.visible;
  const primaryCount = Math.min(visible.length, maxVisible);
  const roving = useRovingRows({
    count: primaryCount,
    onEscape: () => {
      if (!expandedId) return false;
      setExpandedId(null);
      return true;
    },
  });

  const sharedCount = filter.summary.sharedKeys.size;
  const actorNameById = new Map(actors.map(actor => [actor.id, actor.name]));
  const redGlyphId = firstOpenBlockerId(visible);

  // Primary rows share one roving tab stop. Rows behind the overflow disclosure stay plain tab
  // stops and only take Escape.
  const renderFindingRow = (finding: FindingRecord, idx: number) => {
    const isExpanded = expandedId === finding.id;
    const isPrimary = idx < primaryCount;
    return (
      <FindingItemRow
        actorName={actorNameById.get(finding.actorId) ?? finding.actorId}
        agreedCount={agreementCount(finding, filter.summary)}
        buttonRef={roving.registerRow(idx)}
        expanded={isExpanded}
        finding={finding}
        key={finding.id}
        onKeyDown={event => {
          if (isPrimary || event.key === "Escape") roving.handleKeyDown(event, idx);
        }}
        onToggle={() => {
          if (isPrimary) roving.setActiveIndex(idx);
          setExpandedId(isExpanded ? null : finding.id);
        }}
        showRedGlyph={finding.id === redGlyphId}
        tabIndex={isPrimary ? roving.tabIndexFor(idx) : 0}
      />
    );
  };

  return (
    <section
      aria-label={title || m.ui_controls_findings({}, { locale })}
      className={cn("@container/findings flex min-w-0 flex-col gap-4", className)}
      data-slot="findings-panel"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-1">
          {title ? (
            <h3 className="m-0 text-meta font-medium text-muted-foreground">{title}</h3>
          ) : null}
          {headerAccessory}
        </div>
        {sharedCount > 0 ? (
          <span className="text-xs text-subtle tabular-nums">
            {sharedCount.toLocaleString(locale)}{" "}
            {sharedCount === 1
              ? m.ui_controls_shared_spot({}, { locale })
              : m.ui_controls_shared_spots({}, { locale })}
          </span>
        ) : null}
      </div>

      {actors.length > 0 ? (
        <div className="flex flex-col gap-2" data-slot="findings-actors">
          {actors.map(actor => {
            const selected = filter.actorId === actor.id;
            return (
              <FindingActorRow
                actor={actor}
                blockerCount={filter.summary.openBlockersByActor.get(actor.id) ?? 0}
                dimmed={filter.actorId !== null && !selected}
                key={actor.id}
                onToggle={() => filter.toggleActor(actor.id)}
                selected={selected}
              />
            );
          })}
        </div>
      ) : null}

      <div className="flex flex-wrap items-center justify-between gap-2">
        <PillGroup
          aria-label={m.ui_controls_filter_findings({}, { locale })}
          items={severityItems(locale)}
          onChange={filter.setSeverity}
          size="sm"
          value={filter.severity}
        />

        {sharedCount > 0 ? (
          <button
            aria-pressed={filter.agreedOnly}
            className={cn(
              "inline-flex h-7 items-center rounded-pill border px-2.5 text-xs tabular-nums outline-none",
              "transition-colors duration-fast focus-visible:shadow-focus-ring",
              filter.agreedOnly
                ? "border-line-strong bg-selected font-medium text-fg-strong"
                : "border-line bg-canvas text-muted-foreground hover:bg-surface-2 hover:text-fg"
            )}
            data-slot="findings-agreed-toggle"
            onClick={filter.toggleAgreedOnly}
            type="button"
          >
            {actors.length > 2
              ? m.ui_controls_shared_spots_2({}, { locale })
              : m.ui_controls_both_agree({}, { locale })}{" "}
            ({sharedCount.toLocaleString(locale)})
          </button>
        ) : null}
      </div>

      {visible.length === 0 ? (
        <p className="m-0 rounded-lg border border-dashed border-line px-4 py-6 text-center text-small-body text-muted-foreground">
          {emptyMessage}
        </p>
      ) : (
        <div className="flex flex-col gap-2.5">
          <ul className="m-0 flex list-none flex-col gap-2 p-0" data-slot="findings-list">
            {visible.slice(0, primaryCount).map((finding, idx) => renderFindingRow(finding, idx))}
          </ul>

          {visible.length > primaryCount ? (
            <Disclosure
              label={moreFindingsLabel(visible.length - primaryCount, locale)}
              size="sm"
              variant="inline"
            >
              <ul className="m-0 flex list-none flex-col gap-2 p-0">
                {visible
                  .slice(primaryCount)
                  .map((finding, idx) => renderFindingRow(finding, primaryCount + idx))}
              </ul>
            </Disclosure>
          ) : null}
        </div>
      )}
    </section>
  );
}
