import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { toast } from "@compozy/ui";

import {
  useConfirmedLoopExecution,
  type LoopExecutionTarget,
} from "../../../hooks/use-confirmed-loop-execution";
import type { SaveExecutionResultOutcome } from "../../../lib/loop-execution-result";
import { humanizeLoopNodeId } from "../../../lib/loop-node-labels";
import { LoopExecutionSheetView } from "./loop-execution-sheet-view";

export type { LoopExecutionTarget };

export interface LoopExecutionSheetProps {
  workspaceId: string;
  runId: string;
  target: LoopExecutionTarget | null;
  nowMs: number;
  onOpenChange: (open: boolean) => void;
}

function formatStepHeading(target: LoopExecutionTarget | null): string {
  if (!target) return "";
  const label = humanizeLoopNodeId(target.nodeId);
  return label.length === 0 ? label : label.charAt(0).toUpperCase() + label.slice(1);
}

function notifyIncompleteSave(outcome: SaveExecutionResultOutcome): void {
  if (outcome.status !== "incomplete") return;
  const locale = getLocale();
  toast.warning(m.loops_saved_file_is_incomplete({}, { locale }), {
    description: outcome.partialSaved
      ? m.loops_stopped_after_byteswritten_bytes_error(
          {
            bytesWritten: outcome.bytesWritten,
            error: outcome.error,
          },
          { locale }
        )
      : outcome.error,
  });
}

function saveConfirmedResult(
  confirmedId: string | null,
  saveToFile: (fileName: string) => Promise<SaveExecutionResultOutcome>,
  fileName: string
): void {
  if (!confirmedId) return;
  void saveToFile(fileName).then(notifyIncompleteSave);
}

/** Connected S5 execution detail sheet for a Loop run step. */
export function LoopExecutionSheet({
  workspaceId,
  runId,
  target,
  nowMs,
  onOpenChange,
}: LoopExecutionSheetProps) {
  const sheet = useConfirmedLoopExecution(workspaceId, runId, target);

  return (
    <LoopExecutionSheetView
      detailError={sheet.detailError}
      detailPending={sheet.detailPending}
      detailUnconfirmed={sheet.detailUnconfirmed}
      executions={sheet.executions}
      hasMore={sheet.hasMore}
      isLoadingMore={sheet.isLoadingMore}
      listError={sheet.listError}
      listPending={sheet.listPending}
      nowMs={nowMs}
      onLoadMore={sheet.onLoadMore}
      onOpenChange={onOpenChange}
      onRetryDetail={sheet.onRetryDetail}
      onRetryList={sheet.onRetryList}
      onSelect={sheet.onSelect}
      open={sheet.open}
      result={{
        text: sheet.result.text,
        shownBytes: sheet.result.shownBytes,
        totalBytes: sheet.result.totalBytes,
        eof: sheet.result.eof,
        isLoading: sheet.result.isLoading,
        isLoadingNextPage: sheet.result.isLoadingNextPage,
        isError: sheet.result.isError,
        onLoadNextPage: sheet.result.loadNextPage,
        onRetry: sheet.result.retry,
        saveState: sheet.result.saveState,
        onSaveToFile: fileName =>
          saveConfirmedResult(sheet.confirmedId, sheet.result.saveToFile, fileName),
        onCancelSave: sheet.result.cancelSave,
      }}
      round={sheet.round}
      selectedId={sheet.selectedId}
      sessionGone={sheet.sessionGone}
      stepName={formatStepHeading(target)}
      total={sheet.total}
    />
  );
}
