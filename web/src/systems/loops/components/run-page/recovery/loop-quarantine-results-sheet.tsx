import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  Eyebrow,
  ListingRow,
  Pill,
  ScrollArea,
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
  StateGlyph,
} from "@compozy/ui";

import type { BulkQuarantineReport, BulkResultRow } from "../../../lib/loop-quarantine-recovery";

interface LoopQuarantineResultsSheetProps {
  report: BulkQuarantineReport | null;
  /** Number of steps in this cause group that still need a change after an amend. */
  remainingUnchanged?: number;
  isPending?: boolean;
  onOpenChange: (open: boolean) => void;
  /** Repeats the failed subset immediately with NO second confirm dialog. */
  onRepeatFailed: (report: BulkQuarantineReport) => void;
  /** Opens the Retry confirm dialog after a bulk watch change succeeded. */
  onRetryAfterAmend?: (report: BulkQuarantineReport) => void;
}

function reportTitle(report: BulkQuarantineReport, locale = getLocale()): string {
  if (report.action === "requeue") {
    return report.failed === 0 && report.skipped === 0
      ? m.loops_retried_succeeded_value(
          {
            succeeded: report.succeeded,
            value:
              report.succeeded === 1 ? m.loops_step({}, { locale }) : m.loops_steps({}, { locale }),
          },
          { locale }
        )
      : m.loops_retried_succeeded_value_didnt_run(
          { succeeded: report.succeeded, value: report.failed + report.skipped },
          { locale }
        );
  }
  if (report.action === "cancel") {
    return report.failed === 0 && report.skipped === 0
      ? m.loops_canceled_succeeded_value(
          {
            succeeded: report.succeeded,
            value:
              report.succeeded === 1 ? m.loops_step({}, { locale }) : m.loops_steps({}, { locale }),
          },
          { locale }
        )
      : m.loops_canceled_succeeded_value_left(
          { succeeded: report.succeeded, value: report.failed + report.skipped },
          { locale }
        );
  }
  return report.failed === 0
    ? m.loops_updated_succeeded_value(
        {
          succeeded: report.succeeded,
          value:
            report.succeeded === 1 ? m.loops_step({}, { locale }) : m.loops_steps({}, { locale }),
        },
        { locale }
      )
    : m.loops_updated_succeeded_failed_didnt_save(
        { succeeded: report.succeeded, failed: report.failed },
        { locale }
      );
}

function repeatLabel(report: BulkQuarantineReport, locale = getLocale()): string {
  const count = report.failed;
  if (report.action === "requeue") return m.loops_retry_the_count_left({ count }, { locale });
  if (report.action === "cancel") return m.loops_cancel_the_count_left({ count }, { locale });
  return m.loops_change_the_count_left({ count }, { locale });
}

function resolveRetryAfterLabel(
  report: BulkQuarantineReport,
  remainingUnchanged: number,
  locale = getLocale()
): string | null {
  if (report.action !== "amend" || report.succeeded <= 0) return null;
  return remainingUnchanged > 0 || report.failed > 0
    ? m.loops_retry_the_succeeded_changed({ succeeded: report.succeeded }, { locale })
    : m.loops_retry_all({}, { locale });
}

function outcomeGlyph(outcome: BulkResultRow["outcome"]): "failed" | "attention" | "done" {
  if (outcome === "failed") return "failed";
  if (outcome === "skipped") return "attention";
  return "done";
}

function outcomeBadge(
  outcome: BulkResultRow["outcome"],
  locale = getLocale()
): {
  label: string;
  tone: "destructive" | "warning" | "success";
} {
  if (outcome === "failed") return { label: m.loops_failed_2({}, { locale }), tone: "destructive" };
  if (outcome === "skipped") return { label: m.loops_skipped_2({}, { locale }), tone: "warning" };
  return { label: m.loops_done({}, { locale }), tone: "success" };
}

function QuarantineResultRow({ row }: { row: BulkResultRow }) {
  const locale = useLocale();

  const badge = outcomeBadge(row.outcome, locale);
  return (
    <ListingRow
      data-outcome={row.outcome}
      data-testid={`loop-quarantine-result-${row.nodeId}`}
      interactive={false}
    >
      <ListingRow.Icon>
        <StateGlyph state={outcomeGlyph(row.outcome)} />
      </ListingRow.Icon>
      <ListingRow.Main>
        <ListingRow.Title>{row.label}</ListingRow.Title>
        <ListingRow.Description>{row.detail}</ListingRow.Description>
      </ListingRow.Main>
      <ListingRow.Trail>
        <Pill size="xs" tone={badge.tone}>
          {badge.label}
        </Pill>
      </ListingRow.Trail>
    </ListingRow>
  );
}

function QuarantineResultsBody({
  report,
  remainingUnchanged,
  isPending,
  onOpenChange,
  onRepeatFailed,
  onRetryAfterAmend,
}: {
  report: BulkQuarantineReport;
  remainingUnchanged: number;
  isPending: boolean;
  onOpenChange: (open: boolean) => void;
  onRepeatFailed: (report: BulkQuarantineReport) => void;
  onRetryAfterAmend?: (report: BulkQuarantineReport) => void;
}) {
  const locale = useLocale();

  const retryAfterLabel = resolveRetryAfterLabel(report, remainingUnchanged, locale);
  const hasFailures = report.failed > 0;

  return (
    <>
      <SheetHeader className="gap-1.5 border-b border-line px-5 py-4">
        <Eyebrow className={hasFailures ? "text-attn" : "text-muted-foreground"}>
          {m.loops_bulk_results({}, { locale })}
        </Eyebrow>
        <SheetTitle>{reportTitle(report, locale)}</SheetTitle>
        <SheetDescription>
          {m.loops_succeeded_done_skipped_skipped_failed_failed(
            { succeeded: report.succeeded, skipped: report.skipped, failed: report.failed },
            { locale }
          )}
        </SheetDescription>
      </SheetHeader>
      <ScrollArea className="min-h-0 flex-1">
        <div className="divide-y divide-line-soft" data-testid="loop-quarantine-results-list">
          {report.rows.map(row => (
            <QuarantineResultRow key={row.key} row={row} />
          ))}
        </div>
      </ScrollArea>
      <SheetFooter className="flex-row items-center justify-end gap-2 border-t border-line px-5 py-3">
        <Button
          data-testid="loop-quarantine-results-done"
          onClick={() => onOpenChange(false)}
          type="button"
          variant="ghost"
        >
          {m.loops_done({}, { locale })}
        </Button>
        {retryAfterLabel && onRetryAfterAmend ? (
          <Button
            data-testid="loop-quarantine-results-retry-changed"
            disabled={isPending}
            onClick={() => onRetryAfterAmend(report)}
            type="button"
            variant={hasFailures ? "secondary" : "primary"}
          >
            {retryAfterLabel}
          </Button>
        ) : null}
        {hasFailures ? (
          <Button
            data-testid="loop-quarantine-results-repeat-left"
            disabled={isPending}
            onClick={() => onRepeatFailed(report)}
            type="button"
            variant="primary"
          >
            {repeatLabel(report, locale)}
          </Button>
        ) : null}
      </SheetFooter>
    </>
  );
}

/**
 * Per-step results sheet after a bulk quarantine action (failed first, then skipped, then done).
 * Repeating failed items from here runs directly without a second confirm dialog.
 */
export function LoopQuarantineResultsSheet({
  report,
  remainingUnchanged = 0,
  isPending = false,
  onOpenChange,
  onRepeatFailed,
  onRetryAfterAmend,
}: LoopQuarantineResultsSheetProps) {
  return (
    <Sheet onOpenChange={onOpenChange} open={report !== null}>
      <SheetContent
        className="flex w-full flex-col gap-0 p-0 sm:max-w-(--width-modal-sm)"
        data-testid="loop-quarantine-results-sheet"
      >
        {report ? (
          <QuarantineResultsBody
            isPending={isPending}
            onOpenChange={onOpenChange}
            onRepeatFailed={onRepeatFailed}
            onRetryAfterAmend={onRetryAfterAmend}
            remainingUnchanged={remainingUnchanged}
            report={report}
          />
        ) : null}
      </SheetContent>
    </Sheet>
  );
}
