import * as m from "@compozy/i18n/messages/restart";
import { useLocale } from "@compozy/i18n/react";
import { Fragment } from "react";

import { Button, cn, Disclosure, SkeletonRegion, useRelativeTick } from "@compozy/ui";

import { isSingular } from "@/lib/plural";
import { useAttentionJump } from "@/systems/os/hooks/use-attention-jump";

import { useRestartReport } from "../hooks/use-restart-report";
import { useRestartReportActions } from "../hooks/use-restart-report-actions";
import { useRestartReportReveal } from "../hooks/use-restart-report-reveal";
import type { RestartReportTarget } from "../lib/restart-notice-target";
import { restartSentence } from "../lib/restart-report-text";
import {
  continuableItems,
  restartPendingText,
  restartProgressAnnouncement,
  restartReportRows,
  settledRowsLine,
  type RestartItemAction,
} from "../lib/restart-report-view";
import type { RestartReport, RestartReportItem } from "../types";
import { RestartReportHistory } from "./restart-report-history";
import { RestartReportList } from "./restart-report-list";
import { RestartReportSkeleton } from "./restart-report-skeleton";
import { SettingsGroup } from "./settings-group";

/** A notice moves the focus here. The padding keeps its ring off the text and inside the page. */
const FOCUS_TARGET_CLASS =
  "relative -m-2 flex min-w-0 scroll-mt-4 flex-col rounded-xl p-2 outline-none focus-visible:shadow-focus-ring";

export interface RestartReportSectionProps {
  /** The restart that a notice opened. */
  target?: RestartReportTarget;
}

/** What the last restart did, what still needs a person, and the restarts before it. */
export function RestartReportSection({ target }: RestartReportSectionProps) {
  const { scopeKey, report, earlier, isError, isCurrent, isRetrying, retry, refresh } =
    useRestartReport();
  const nowMs = useRelativeTick(report?.id ?? "");
  const ref = useRestartReportReveal(target, isCurrent, refresh);
  return (
    <div
      className={cn(FOCUS_TARGET_CLASS, "gap-8")}
      data-testid="settings-restart-report"
      ref={ref}
      tabIndex={-1}
    >
      {/* Another scope starts new, so it shows no click result or open row of this one. */}
      <Fragment key={scopeKey}>
        {report ? (
          // A new restart starts without the results of the clicks on the last one.
          <LastRestart key={report.id} nowMs={nowMs} report={report} />
        ) : (
          <NoReport
            isEmpty={report === null}
            isError={isError}
            isRetrying={isRetrying}
            onRetry={retry}
          />
        )}
        {earlier.length > 0 ? (
          <RestartReportHistory nowMs={nowMs} restarts={earlier} target={target} />
        ) : null}
      </Fragment>
    </div>
  );
}

function NoReport({
  isEmpty,
  isError,
  isRetrying,
  onRetry,
}: {
  isEmpty: boolean;
  isError: boolean;
  isRetrying: boolean;
  onRetry: () => void;
}) {
  const locale = useLocale();
  if (!isEmpty && !isError) {
    return (
      <SkeletonRegion label={m.restart_report_loading({}, { locale })}>
        <RestartReportSkeleton />
      </SkeletonRegion>
    );
  }
  return (
    <SettingsGroup title={m.restart_report_title({}, { locale })}>
      <div className="flex min-h-14 items-center justify-between gap-3 px-4 py-2.5">
        <p className="text-small-body text-muted-foreground" role={isError ? "alert" : undefined}>
          {isError
            ? m.restart_report_load_failed({}, { locale })
            : m.restart_report_empty({}, { locale })}
        </p>
        {isError ? (
          <Button disabled={isRetrying} onClick={onRetry} size="sm" type="button" variant="neutral">
            {m.restart_try_again({}, { locale })}
          </Button>
        ) : null}
      </div>
    </SettingsGroup>
  );
}

function LastRestart({ report, nowMs }: { report: RestartReport; nowMs: number }) {
  const locale = useLocale();
  const jumpToSession = useAttentionJump();
  const { acted, continueItem, continueAll, runAgain } = useRestartReportActions();
  const rows = restartReportRows(report, acted);
  const continuable = continuableItems(rows);
  const act = (action: RestartItemAction, item: RestartReportItem) => {
    if (action === "continue") continueItem(item);
    else if (action === "run_again") runAgain(item);
    else
      jumpToSession({
        sessionId: item.session_id ?? "",
        workspaceId: item.workspace_id ?? "",
        reuseSessionWindow: true,
      });
  };
  const pending = restartPendingText(report, locale);
  const isQuiet =
    rows.needsYou.length === 0 &&
    rows.settled.length === 0 &&
    pending === null &&
    report.hidden.items === 0;
  return (
    <div className={cn(FOCUS_TARGET_CLASS, "gap-2.5")} data-restart-id={report.id} tabIndex={-1}>
      <span className="sr-only" role="status">
        {restartProgressAnnouncement(acted, locale)}
      </span>
      <SettingsGroup
        action={
          continuable.length > 1 ? (
            <Button
              data-testid="settings-restart-continue-all"
              onClick={event => {
                // The button goes away when the work starts, so the report keeps the focus.
                event.currentTarget
                  .closest<HTMLElement>("[data-restart-id]")
                  ?.focus({ preventScroll: true });
                continueAll(report.id, continuable);
              }}
              size="sm"
              type="button"
              variant="neutral"
            >
              {m.restart_report_continue_all(
                { count: continuable.length.toLocaleString(locale) },
                { locale }
              )}
            </Button>
          ) : undefined
        }
        bare={rows.needsYou.length === 0}
        data-testid="settings-restart-last"
        description={[restartSentence(report, nowMs, locale), pending].filter(Boolean).join(" ")}
        title={m.restart_report_title({}, { locale })}
      >
        {rows.needsYou.length > 0 ? (
          <RestartReportList
            aria-label={m.restart_report_needs_you({}, { locale })}
            nowMs={nowMs}
            onAct={act}
            restartId={report.id}
            rows={rows.needsYou}
          />
        ) : null}
      </SettingsGroup>
      {rows.settled.length > 0 ? (
        <Disclosure
          data-testid="settings-restart-settled"
          label={settledRowsLine(rows.settled, locale)}
          size="md"
          variant="framed"
        >
          <RestartReportList nowMs={nowMs} onAct={act} restartId={report.id} rows={rows.settled} />
        </Disclosure>
      ) : null}
      {isQuiet ? (
        <p className="text-small-body text-muted-foreground">
          {m.restart_report_nothing({}, { locale })}
        </p>
      ) : null}
      <HiddenItems count={report.hidden.items} />
    </div>
  );
}

function HiddenItems({ count }: { count: number }) {
  const locale = useLocale();
  if (count === 0) return null;
  const values = { count: count.toLocaleString(locale) };
  return (
    <p className="text-meta text-muted-foreground" data-testid="settings-restart-hidden">
      {isSingular(count, locale)
        ? m.restart_hidden_one(values, { locale })
        : m.restart_hidden_other(values, { locale })}
    </p>
  );
}
