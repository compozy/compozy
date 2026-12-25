"use client";

import * as m from "@compozy/i18n/messages/ui_controls";
import { useLocale } from "@compozy/i18n/react";
import { useState, type ReactNode } from "react";

import { cn } from "../../lib/utils";
import {
  layoutActivityLog,
  type ActivityLogEntry,
  type ActivityLogStatus,
} from "./activity-log-layout";
import { ActivityRowRail } from "./activity-log-rail";

export type { ActivityLogEntry, ActivityLogStatus } from "./activity-log-layout";

export interface ActivityLogProps {
  /** Optional sentence-case heading above the log. */
  title?: string;
  /** Optional accessory beside the title (for example a `HelpTip`). */
  headerAccessory?: ReactNode;
  /** Optional quiet summary text on the top right. */
  summary?: string;
  /** Ordered entries read top-to-bottom like a story. */
  entries: readonly ActivityLogEntry[];
  emptyMessage?: string;
  className?: string;
}

/** Screen-reader words for the rail dot. `done` is the calm default and stays silent. */
const STATUS_WORD = {
  done: null,
  running: m.ui_controls_in_progress,
  attention: m.ui_controls_needs_attention,
  failed: m.ui_controls_failed,
} satisfies Record<ActivityLogStatus, (() => string) | null>;

function ActivityEntrySentence({ entry }: { entry: ActivityLogEntry }) {
  const locale = useLocale();
  const statusWord = STATUS_WORD[entry.status ?? "done"]?.({}, { locale });
  return (
    <>
      <span className="min-w-0 flex-1 text-small-body leading-snug text-fg">
        {statusWord ? <span className="sr-only">{statusWord}: </span> : null}
        {entry.actor ? <span className="font-medium text-fg-strong">{entry.actor} </span> : null}
        <span className="text-muted-foreground">{entry.action}</span>
        {entry.subject ? (
          <span className="mx-1 inline-block rounded-xs bg-surface-2 px-1.5 py-0.5 align-baseline text-xs font-medium text-fg">
            {entry.subject}
          </span>
        ) : null}
        {entry.after ? <span className="text-muted-foreground">{entry.after}</span> : null}
      </span>

      {entry.timeLabel ? (
        <span className="shrink-0 text-xs text-subtle tabular-nums">{entry.timeLabel}</span>
      ) : null}
    </>
  );
}

const SENTENCE_ROW_CLASS = "flex min-w-0 items-baseline justify-between gap-3 rounded-sm text-left";

function ActivityEntryBody({
  entry,
  expanded,
  onToggle,
}: {
  entry: ActivityLogEntry;
  expanded: boolean;
  onToggle: () => void;
}) {
  return (
    <div className="flex min-w-0 flex-1 flex-col pt-0.5 pb-4">
      {entry.detail ? (
        <button
          aria-expanded={expanded}
          className={cn(
            SENTENCE_ROW_CLASS,
            "cursor-pointer outline-none transition-colors duration-fast hover:text-fg-strong focus-visible:shadow-focus-ring"
          )}
          data-slot="activity-log-toggle"
          onClick={onToggle}
          type="button"
        >
          <ActivityEntrySentence entry={entry} />
        </button>
      ) : (
        <div className={SENTENCE_ROW_CLASS}>
          <ActivityEntrySentence entry={entry} />
        </div>
      )}

      {entry.quote ? (
        <p className="mt-1.5 mb-0 border-l-2 border-line-strong pl-2.5 text-meta leading-relaxed text-muted-foreground">
          {entry.quote}
        </p>
      ) : null}

      {expanded && entry.detail ? (
        <p
          className="mt-2 mb-0 rounded-md bg-canvas-soft px-3 py-2 text-xs leading-relaxed text-muted-foreground"
          data-slot="activity-log-detail"
        >
          {entry.detail}
        </p>
      ) : null}
    </div>
  );
}

/**
 * Plain-English fork-and-join activity feed ported from AffectUI `agent-activity-log-clean.tsx`.
 * Reads top to bottom like a calm story; parallel work forks onto side rails and merges back
 * when combined. Entries with `detail` toggle it inline; the others are plain text.
 */
export function ActivityLog({
  title,
  headerAccessory,
  summary,
  entries,
  emptyMessage: providedEmptyMessage,
  className,
}: ActivityLogProps) {
  const locale = useLocale();
  const emptyMessage =
    providedEmptyMessage === undefined
      ? m.ui_controls_no_activity_yet({}, { locale })
      : providedEmptyMessage;
  const [expandedId, setExpandedId] = useState<string | null>(null);
  const layout = layoutActivityLog(entries);

  return (
    <section
      aria-label={title || m.ui_controls_activity_log({}, { locale })}
      className={cn("flex min-w-0 flex-col gap-3", className)}
      data-slot="activity-log"
    >
      {title || headerAccessory || summary ? (
        <div className="flex items-center justify-between gap-2">
          <div className="flex min-w-0 items-center gap-1">
            {title ? (
              <h3 className="m-0 text-meta font-medium text-muted-foreground">{title}</h3>
            ) : null}
            {headerAccessory}
          </div>
          {summary ? (
            <span className="shrink-0 text-xs text-subtle tabular-nums">{summary}</span>
          ) : null}
        </div>
      ) : null}

      {layout.rows.length === 0 ? (
        <p className="m-0 text-small-body text-muted-foreground">{emptyMessage}</p>
      ) : (
        <ol className="m-0 flex list-none flex-col p-0" data-slot="activity-log-list">
          {layout.rows.map(row => {
            const { entry } = row;
            const expanded = Boolean(entry.detail) && expandedId === entry.id;
            return (
              <li
                className="flex min-w-0 items-stretch"
                data-entry-id={entry.id}
                data-lane={row.lane}
                key={entry.id}
              >
                <ActivityRowRail gutterWidth={layout.gutterWidth} row={row} />
                <ActivityEntryBody
                  entry={entry}
                  expanded={expanded}
                  onToggle={() => setExpandedId(expanded ? null : entry.id)}
                />
              </li>
            );
          })}
        </ol>
      )}
    </section>
  );
}
