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

function reportTitle(report: BulkQuarantineReport): string {
  if (report.action === "requeue") {
    return report.failed === 0 && report.skipped === 0
      ? `Retried ${report.succeeded} ${report.succeeded === 1 ? "step" : "steps"}`
      : `Retried ${report.succeeded}, ${report.failed + report.skipped} didn't run`;
  }
  if (report.action === "cancel") {
    return report.failed === 0 && report.skipped === 0
      ? `Canceled ${report.succeeded} ${report.succeeded === 1 ? "step" : "steps"}`
      : `Canceled ${report.succeeded}, ${report.failed + report.skipped} left`;
  }
  return report.failed === 0
    ? `Updated ${report.succeeded} ${report.succeeded === 1 ? "step" : "steps"}`
    : `Updated ${report.succeeded}, ${report.failed} didn't save`;
}

function repeatLabel(report: BulkQuarantineReport): string {
  const count = report.failed;
  if (report.action === "requeue") return `Retry the ${count} left`;
  if (report.action === "cancel") return `Cancel the ${count} left`;
  return `Change the ${count} left`;
}

function resolveRetryAfterLabel(
  report: BulkQuarantineReport,
  remainingUnchanged: number
): string | null {
  if (report.action !== "amend" || report.succeeded <= 0) return null;
  return remainingUnchanged > 0 || report.failed > 0
    ? `Retry the ${report.succeeded} changed…`
    : "Retry all…";
}

function outcomeGlyph(outcome: BulkResultRow["outcome"]): "failed" | "attention" | "done" {
  if (outcome === "failed") return "failed";
  if (outcome === "skipped") return "attention";
  return "done";
}

function outcomeBadge(outcome: BulkResultRow["outcome"]): {
  label: string;
  tone: "destructive" | "warning" | "success";
} {
  if (outcome === "failed") return { label: "Failed", tone: "destructive" };
  if (outcome === "skipped") return { label: "Skipped", tone: "warning" };
  return { label: "Done", tone: "success" };
}

function QuarantineResultRow({ row }: { row: BulkResultRow }) {
  const badge = outcomeBadge(row.outcome);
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
  const retryAfterLabel = resolveRetryAfterLabel(report, remainingUnchanged);
  const hasFailures = report.failed > 0;

  return (
    <>
      <SheetHeader className="gap-1.5 border-b border-line px-5 py-4">
        <Eyebrow className={hasFailures ? "text-attn" : "text-muted-foreground"}>
          Bulk results
        </Eyebrow>
        <SheetTitle>{reportTitle(report)}</SheetTitle>
        <SheetDescription>
          {`${report.succeeded} done · ${report.skipped} skipped · ${report.failed} failed`}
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
          Done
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
            {repeatLabel(report)}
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
