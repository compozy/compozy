import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import {
  Alert,
  AlertDescription,
  AlertTitle,
  Button,
  ScrollArea,
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
  SkeletonRegion,
  SkeletonRows,
  cn,
} from "@compozy/ui";

import type { LoopExecutionResultSaveState } from "../../../hooks/use-loop-executions";
import {
  buildSupersededByMap,
  executionDisplayStatus,
  executionResultFileName,
  executionResultLanguage,
  executionStatusChip,
  type LoopExecutionDisplayStatus,
} from "../../../lib/loop-execution-view";
import type { LoopExecution } from "../../../types";
import { LoopNodeStateChip } from "../loop-node-state-chip";
import {
  AttemptFacts,
  AttemptOutcome,
  ExecutionDetailFallback,
} from "./loop-execution-attempt-details";
import { LoopExecutionList } from "./loop-execution-list";
import { LoopExecutionResult } from "./loop-execution-result";

export interface LoopExecutionSheetViewProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  stepName: string;
  round: number;
  executions: readonly LoopExecution[];
  total: number;
  selectedId: string | null;
  onSelect: (executionId: string) => void;
  listPending?: boolean;
  listError?: boolean;
  onRetryList?: () => void;
  detailPending?: boolean;
  detailError?: boolean;
  detailUnconfirmed?: boolean;
  onRetryDetail?: () => void;
  hasMore?: boolean;
  isLoadingMore?: boolean;
  onLoadMore?: () => void;
  sessionGone?: boolean;
  nowMs: number;
  result: {
    text: string;
    shownBytes: number;
    totalBytes: number;
    eof: boolean;
    isLoading: boolean;
    isLoadingNextPage: boolean;
    isError: boolean;
    onLoadNextPage: () => void;
    onRetry: () => void;
    saveState: LoopExecutionResultSaveState;
    onSaveToFile: (fileName: string) => void;
    onCancelSave: () => void;
  };
}

function selectSheetExecution(
  executions: readonly LoopExecution[],
  selectedId: string | null,
  total: number,
  detailUnconfirmed: boolean
) {
  const supersededBy = buildSupersededByMap(executions);
  const selected = detailUnconfirmed
    ? null
    : selectedId
      ? (executions.find(entry => entry.id === selectedId) ?? null)
      : (executions[0] ?? null);
  const effectiveTotal = Math.max(total, executions.length);
  const several = effectiveTotal > 1;
  const displayStatus = selected
    ? executionDisplayStatus(selected.status, supersededBy.has(selected.id))
    : null;
  return { supersededBy, selected, effectiveTotal, several, displayStatus };
}

function shouldShowListError(
  listError: boolean,
  executionsCount: number,
  detailPending: boolean,
  detailError: boolean,
  detailUnconfirmed: boolean
): boolean {
  return listError && executionsCount === 0 && !detailPending && !detailError && !detailUnconfirmed;
}

function ExecutionSheetBody({
  executions,
  selected,
  selectedId,
  displayStatus,
  supersededBy,
  effectiveTotal,
  several,
  stepName,
  listPending,
  listError,
  onRetryList,
  detailPending,
  detailError,
  detailUnconfirmed,
  onRetryDetail,
  hasMore,
  isLoadingMore,
  onLoadMore,
  onSelect,
  sessionGone,
  nowMs,
  result,
}: Pick<
  LoopExecutionSheetViewProps,
  | "executions"
  | "selectedId"
  | "stepName"
  | "onRetryList"
  | "onRetryDetail"
  | "onLoadMore"
  | "onSelect"
  | "nowMs"
  | "result"
> & {
  selected: LoopExecution | null;
  displayStatus: LoopExecutionDisplayStatus | null;
  supersededBy: Map<string, { id: string; attempt: number }>;
  effectiveTotal: number;
  several: boolean;
  listPending: boolean;
  listError: boolean;
  detailPending: boolean;
  detailError: boolean;
  detailUnconfirmed: boolean;
  hasMore: boolean;
  isLoadingMore: boolean;
  sessionGone: boolean;
}) {
  const locale = useLocale();

  if (listPending) {
    return (
      <SkeletonRegion
        className="flex min-h-0 flex-1 flex-col p-4"
        label={m.loops_loading_attempts({}, { locale })}
      >
        <SkeletonRows count={6} />
      </SkeletonRegion>
    );
  }
  if (
    shouldShowListError(listError, executions.length, detailPending, detailError, detailUnconfirmed)
  ) {
    return (
      <div className="p-5">
        <Alert data-testid="loop-execution-list-error" variant="neutral">
          <AlertTitle>{m.loops_couldnt_load_attempts({}, { locale })}</AlertTitle>
          {onRetryList ? (
            <AlertDescription>
              <Button onClick={onRetryList} size="sm" type="button" variant="outline">
                {m.loops_try_again({}, { locale })}
              </Button>
            </AlertDescription>
          ) : null}
        </Alert>
      </div>
    );
  }
  if (selected === null || displayStatus === null) {
    const fallback = (
      <ExecutionDetailFallback
        detailError={detailError}
        detailPending={detailPending}
        detailUnconfirmed={detailUnconfirmed}
        onRetryDetail={onRetryDetail}
      />
    );
    if (!several || executions.length === 0) {
      return fallback;
    }
    return (
      <div className="flex min-h-0 flex-1">
        <LoopExecutionList
          executions={executions}
          hasMore={hasMore}
          isLoadingMore={isLoadingMore}
          onLoadMore={onLoadMore}
          onSelect={onSelect}
          selectedId={selectedId ?? ""}
          supersededBy={supersededBy}
          total={effectiveTotal}
        />
        <div className="flex min-h-0 min-w-0 flex-1 flex-col">{fallback}</div>
      </div>
    );
  }

  const isJson = executionResultLanguage(result.text, result.eof) === "json";
  return (
    <div className="flex min-h-0 flex-1">
      {several ? (
        <LoopExecutionList
          executions={executions}
          hasMore={hasMore}
          isLoadingMore={isLoadingMore}
          onLoadMore={onLoadMore}
          onSelect={onSelect}
          selectedId={selected.id}
          supersededBy={supersededBy}
          total={effectiveTotal}
        />
      ) : null}
      <ScrollArea className="min-h-0 min-w-0 flex-1">
        <div
          className="flex flex-col gap-5 px-5 pt-4 pb-4 has-data-[testid=loop-execution-result-paging]:pb-0"
          key={selected.id}
        >
          <div className="flex items-center gap-2.5">
            <span
              className="text-item-title font-medium text-fg-strong"
              data-testid="loop-execution-heading"
            >
              {m.loops_attempt_2({}, { locale })} {selected.attempt}
            </span>
            <LoopNodeStateChip chip={executionStatusChip(displayStatus, locale)} />
          </div>
          <AttemptOutcome
            displayStatus={displayStatus}
            execution={selected}
            onSelect={onSelect}
            replacedBy={supersededBy.get(selected.id)}
          />
          <AttemptFacts execution={selected} nowMs={nowMs} sessionGone={sessionGone} />
          <LoopExecutionResult
            displayStatus={displayStatus}
            eof={result.eof}
            fileName={executionResultFileName(stepName, selected.attempt, isJson)}
            hasResult={selected.has_result}
            isError={result.isError}
            isLoading={result.isLoading}
            isLoadingNextPage={result.isLoadingNextPage}
            onCancelSave={result.onCancelSave}
            onLoadNextPage={result.onLoadNextPage}
            onRetry={result.onRetry}
            onSaveToFile={result.onSaveToFile}
            saveState={result.saveState}
            shownBytes={result.shownBytes}
            text={result.text}
            totalBytes={result.totalBytes}
          />
        </div>
      </ScrollArea>
    </div>
  );
}

/** Pure presentational sheet for one step's execution attempts and paged result. */
export function LoopExecutionSheetView({
  open,
  onOpenChange,
  stepName,
  round,
  executions,
  total,
  selectedId,
  onSelect,
  listPending = false,
  listError = false,
  onRetryList,
  detailPending = false,
  detailError = false,
  detailUnconfirmed = false,
  onRetryDetail,
  hasMore = false,
  isLoadingMore = false,
  onLoadMore,
  sessionGone = false,
  nowMs,
  result,
}: LoopExecutionSheetViewProps) {
  const locale = useLocale();

  const { supersededBy, selected, effectiveTotal, several, displayStatus } = selectSheetExecution(
    executions,
    selectedId,
    total,
    detailUnconfirmed
  );
  const count =
    !listPending && several ? m.loops_effectivetotal_attempts({ effectiveTotal }, { locale }) : "";

  return (
    <Sheet onOpenChange={onOpenChange} open={open}>
      <SheetContent
        className={cn(
          "flex w-full flex-col gap-0 p-0",
          several ? "sm:max-w-(--width-modal-lg)" : "sm:max-w-(--width-modal-sm)"
        )}
        data-testid="loop-execution-sheet"
      >
        <SheetHeader className="border-b border-line-soft px-5 py-4">
          <SheetTitle>{stepName}</SheetTitle>
          <SheetDescription>
            {m.loops_round({}, { locale })} {round}
            {count}
          </SheetDescription>
        </SheetHeader>
        <ExecutionSheetBody
          detailError={detailError}
          detailPending={detailPending}
          detailUnconfirmed={detailUnconfirmed}
          displayStatus={displayStatus}
          effectiveTotal={effectiveTotal}
          executions={executions}
          hasMore={hasMore}
          isLoadingMore={isLoadingMore}
          listError={listError}
          listPending={listPending}
          nowMs={nowMs}
          onLoadMore={onLoadMore}
          onRetryDetail={onRetryDetail}
          onRetryList={onRetryList}
          onSelect={onSelect}
          result={result}
          selected={selected}
          selectedId={selectedId}
          sessionGone={sessionGone}
          several={several}
          stepName={stepName}
          supersededBy={supersededBy}
        />
      </SheetContent>
    </Sheet>
  );
}
