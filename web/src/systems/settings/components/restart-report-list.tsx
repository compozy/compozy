import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/restart";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";

import { Button, cn, StateGlyph } from "@compozy/ui";

import { restartItemLabel } from "../lib/restart-impact-view";
import {
  restartOutcomeText,
  restartReportItemKey,
  restartRowDetail,
  type RestartItemAction,
  type RestartReportRow,
} from "../lib/restart-report-view";
import type { RestartReportItem } from "../types";
import { RestartItemIcon } from "./restart-item-icon";

const VISIBLE_ROWS = 12;

export interface RestartReportListProps {
  rows: readonly RestartReportRow[];
  /** The restart that owns the list. */
  restartId: string;
  nowMs: number;
  /** Absent in a list that only shows what happened. */
  onAct?: (action: RestartItemAction, item: RestartReportItem) => void;
  "aria-label"?: string;
  "data-testid"?: string;
}

/** One line for each item: what it is, where it ran, and what happened or what to do. */
export function RestartReportList({
  rows,
  restartId,
  nowMs,
  onAct,
  "aria-label": label,
  "data-testid": testId,
}: RestartReportListProps) {
  const locale = useLocale();
  const [expanded, setExpanded] = useState(false);
  const rest = rows.length - VISIBLE_ROWS;
  // One row behind a button costs the same height as the button.
  const folds = rest > 1;
  const shown = folds && !expanded ? rows.slice(0, VISIBLE_ROWS) : rows;
  return (
    <>
      <ul aria-label={label} className="flex flex-col" data-testid={testId}>
        {shown.map(row => (
          <ReportRow
            detail={restartRowDetail(row, { restartId, nowMs, locale })}
            key={restartReportItemKey(row.item)}
            onAct={onAct}
            row={row}
          />
        ))}
      </ul>
      {folds ? (
        <div className="border-t border-line-soft px-2 py-1.5">
          <Button
            aria-expanded={expanded}
            onClick={() => setExpanded(value => !value)}
            size="sm"
            type="button"
            variant="ghost"
          >
            {expanded
              ? m.restart_show_fewer({}, { locale })
              : m.restart_show_more({ count: rest.toLocaleString(locale) }, { locale })}
          </Button>
        </div>
      ) : null}
    </>
  );
}

function ReportRow({
  row,
  detail,
  onAct,
}: {
  row: RestartReportRow;
  detail: string;
  onAct: RestartReportListProps["onAct"];
}) {
  const locale = useLocale();
  const { item, state } = row;
  const isCommand = item.label !== "" && (item.kind === "terminal" || item.kind === "process");
  return (
    <li
      className="flex min-h-14 min-w-0 items-center gap-3 px-4 py-2.5 outline-none not-first:border-t not-first:border-line-soft focus-visible:shadow-focus-inset"
      tabIndex={-1}
    >
      <span className="grid size-4 shrink-0 place-items-center">
        {state === "settled" ? (
          <RestartItemIcon kind={item.kind} />
        ) : (
          <StateGlyph size="md" state={state === "attention" ? "attention" : "running"} />
        )}
      </span>
      <div className="flex min-w-0 flex-1 flex-col gap-0.5">
        <span
          className={cn(
            "text-small-body wrap-anywhere text-fg-strong",
            isCommand ? "font-mono" : "font-medium"
          )}
        >
          {restartItemLabel(item, locale)}
        </span>
        {detail ? (
          <span className="text-meta text-pretty wrap-anywhere text-muted-foreground">
            {detail}
          </span>
        ) : null}
      </div>
      <div className="flex shrink-0 items-center gap-2 text-meta text-muted-foreground tabular-nums">
        <RowStateText row={row} />
        {row.action && onAct ? (
          <RowAction
            action={row.action}
            isPrimary={state === "attention" && row.action !== "open"}
            item={item}
            onAct={onAct}
          />
        ) : null}
      </div>
    </li>
  );
}

function RowStateText({ row: { item, state } }: { row: RestartReportRow }) {
  const locale = useLocale();
  switch (state) {
    case "starting":
      return m.restart_report_starting({}, { locale });
    case "running":
      return m.restart_report_running({}, { locale });
    case "settled":
      return <span>{restartOutcomeText(item, locale)}</span>;
    case "attention":
      return null;
  }
}

function actionText(action: RestartItemAction, locale: Locale): string {
  switch (action) {
    case "continue":
      return m.restart_report_continue({}, { locale });
    case "run_again":
      return m.restart_report_run_again({}, { locale });
    case "open":
      return m.restart_report_open_session({}, { locale });
  }
}

function RowAction({
  action,
  isPrimary,
  item,
  onAct,
}: {
  action: RestartItemAction;
  /** The step that a person must take, and not one that is only possible. */
  isPrimary: boolean;
  item: RestartReportItem;
  onAct: NonNullable<RestartReportListProps["onAct"]>;
}) {
  const locale = useLocale();
  const text = actionText(action, locale);
  return (
    <Button
      aria-label={m.restart_report_action_label(
        { action: text, item: restartItemLabel(item, locale) },
        { locale }
      )}
      onClick={event => {
        // The button goes away when the work starts, so its row keeps the place of the focus.
        if (action !== "open") event.currentTarget.closest("li")?.focus({ preventScroll: true });
        onAct(action, item);
      }}
      size="sm"
      type="button"
      variant={isPrimary ? "neutral" : "ghost"}
    >
      {text}
    </Button>
  );
}
