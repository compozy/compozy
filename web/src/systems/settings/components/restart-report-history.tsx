import * as m from "@compozy/i18n/messages/restart";
import { useLocale } from "@compozy/i18n/react";
import { ChevronRight } from "@compozy/ui/icons";
import { useState } from "react";

import {
  Button,
  cn,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  SkeletonRegion,
} from "@compozy/ui";

import { useEarlierRestart } from "../hooks/use-restart-report";
import type { RestartReportTarget } from "../lib/restart-notice-target";
import {
  hasRestartCounts,
  restartCountsLine,
  restartSummaryWhen,
  restartTitle,
} from "../lib/restart-report-text";
import type { RestartReportRow } from "../lib/restart-report-view";
import type { RestartSummary } from "../types";
import { RestartReportList } from "./restart-report-list";
import { SettingsGroup } from "./settings-group";
import { SettingRowSkeleton } from "./settings-page-skeleton";

const VISIBLE_RESTARTS = 5;
const ROW_CLASS =
  "flex min-h-14 w-full min-w-0 scroll-mt-4 items-center gap-3 px-4 py-2.5 text-start";
const DIVIDER_CLASS = "not-first:border-t not-first:border-line-soft";

export interface RestartReportHistoryProps {
  restarts: readonly RestartSummary[];
  nowMs: number;
  /** The restart that a notice opened. Its row starts open. */
  target?: RestartReportTarget;
}

/** The restarts before the newest one, in short rows that open. */
export function RestartReportHistory({ restarts, nowMs, target }: RestartReportHistoryProps) {
  const locale = useLocale();
  const [expanded, setExpanded] = useState(false);
  const targetIndex = restarts.findIndex(({ id }) => id === target?.restartId);
  const visible = Math.max(VISIBLE_RESTARTS, targetIndex + 1);
  const rest = restarts.length - visible;
  const shown = rest > 1 && !expanded ? restarts.slice(0, visible) : restarts;
  return (
    <SettingsGroup
      data-testid="settings-restart-history"
      title={m.restart_report_earlier({}, { locale })}
    >
      <ul className="flex flex-col">
        {shown.map(restart => {
          const isTarget = restart.id === target?.restartId;
          return (
            <HistoryRow
              defaultOpen={isTarget}
              // A new notice opens the row again after the person closed it.
              key={isTarget ? `${restart.id}:${target?.visit}` : restart.id}
              nowMs={nowMs}
              restart={restart}
            />
          );
        })}
      </ul>
      {rest > 1 ? (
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
    </SettingsGroup>
  );
}

function HistoryRow({
  restart,
  nowMs,
  defaultOpen,
}: {
  restart: RestartSummary;
  nowMs: number;
  defaultOpen: boolean;
}) {
  const locale = useLocale();
  const [open, setOpen] = useState(defaultOpen);
  const canOpen = hasRestartCounts(restart.counts);
  const text = (
    <>
      <ChevronRight
        aria-hidden="true"
        className={cn(
          "size-3.5 shrink-0 text-faint transition-transform duration-base ease-out motion-reduce:transition-none",
          open && "rotate-90",
          !canOpen && "invisible"
        )}
      />
      <span className="flex min-w-0 flex-1 flex-col gap-0.5">
        <span className="text-small-body font-medium text-fg-strong">
          {restartTitle(restart, locale)}
        </span>
        <span className="text-meta text-muted-foreground">
          {restartCountsLine(restart.counts, locale)}
        </span>
      </span>
      <span className="shrink-0 text-meta text-muted-foreground tabular-nums">
        {restartSummaryWhen(restart, nowMs, locale)}
      </span>
    </>
  );
  if (!canOpen) {
    return (
      <li
        className={cn(ROW_CLASS, DIVIDER_CLASS, "outline-none focus-visible:shadow-focus-inset")}
        data-restart-id={restart.id}
        tabIndex={-1}
      >
        {text}
      </li>
    );
  }
  return (
    <li className={DIVIDER_CLASS}>
      <Collapsible onOpenChange={setOpen} open={open}>
        <CollapsibleTrigger
          className={cn(
            ROW_CLASS,
            "outline-none hover:bg-surface-2 focus-visible:shadow-focus-inset"
          )}
          data-restart-id={restart.id}
          type="button"
        >
          {text}
        </CollapsibleTrigger>
        <CollapsibleContent className="border-t border-line-soft bg-sunken">
          <EarlierRestart id={restart.id} nowMs={nowMs} />
        </CollapsibleContent>
      </Collapsible>
    </li>
  );
}

function EarlierRestart({ id, nowMs }: { id: string; nowMs: number }) {
  const locale = useLocale();
  const report = useEarlierRestart(id);
  if (report.data) {
    // The open items of older restarts are in their own rows.
    const rows = report.data.items.flatMap((item): RestartReportRow[] =>
      item.restart_id === id ? [{ item, state: "settled", progress: null, action: null }] : []
    );
    return <RestartReportList nowMs={nowMs} restartId={id} rows={rows} />;
  }
  if (report.isError) {
    return (
      <div className="flex min-h-14 items-center justify-between gap-3 px-4 py-2.5">
        <p className="text-small-body text-muted-foreground" role="alert">
          {m.restart_report_item_load_failed({}, { locale })}
        </p>
        <Button
          disabled={report.isFetching}
          onClick={() => void report.refetch()}
          size="sm"
          type="button"
          variant="neutral"
        >
          {m.restart_try_again({}, { locale })}
        </Button>
      </div>
    );
  }
  return (
    <SkeletonRegion label={m.restart_report_loading({}, { locale })}>
      <SettingRowSkeleton control="none" description={1} />
    </SkeletonRegion>
  );
}
