import { ArrowUpRight, CircleSlash } from "@compozy/ui/icons";
import { Link } from "@tanstack/react-router";

import {
  Alert,
  AlertDescription,
  AlertTitle,
  Button,
  Empty,
  Pill,
  PropertyRow,
  ScrollArea,
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
  SkeletonRegion,
  SkeletonRows,
  Time,
  cn,
  formatDuration,
} from "@compozy/ui";

import type { LoopExecutionResultSaveState } from "../../../hooks/use-loop-executions";
import {
  buildSupersededByMap,
  executionDisplayStatus,
  executionFailureWords,
  executionResultFileName,
  executionResultLanguage,
  executionStatusChip,
  type LoopExecutionDisplayStatus,
} from "../../../lib/loop-execution-view";
import { formatTokenCount } from "../../../lib/loop-runs-view";
import type { LoopExecution } from "../../../types";
import { LoopNodeStateChip } from "../loop-node-state-chip";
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

function AttemptOutcome({
  execution,
  displayStatus,
  replacedBy,
  onSelect,
}: {
  execution: LoopExecution;
  displayStatus: LoopExecutionDisplayStatus;
  replacedBy?: { id: string; attempt: number };
  onSelect: (executionId: string) => void;
}) {
  if (displayStatus === "failed") {
    return (
      <Alert data-testid="loop-execution-outcome" variant="destructive">
        <AlertTitle>
          Failed: {executionFailureWords(execution.failure_kind) ?? "no reason recorded"}
        </AlertTitle>
        {execution.error ? (
          <AlertDescription>
            <span className="font-mono text-mono-id whitespace-pre-wrap">{execution.error}</span>
          </AlertDescription>
        ) : null}
      </Alert>
    );
  }
  if (displayStatus === "canceled") {
    return (
      <Alert data-testid="loop-execution-outcome" variant="neutral">
        <AlertTitle>Canceled before it finished</AlertTitle>
        {execution.error ? <AlertDescription>{execution.error}</AlertDescription> : null}
      </Alert>
    );
  }
  if (displayStatus === "superseded") {
    return (
      <Alert data-testid="loop-execution-outcome" variant="neutral">
        <AlertTitle>Replaced by a newer attempt</AlertTitle>
        {replacedBy ? (
          <AlertDescription>
            <button
              className="underline underline-offset-2 hover:text-fg-strong"
              data-testid="loop-execution-go-to-replacement"
              onClick={() => onSelect(replacedBy.id)}
              type="button"
            >
              Go to attempt {replacedBy.attempt}
            </button>
          </AlertDescription>
        ) : null}
      </Alert>
    );
  }
  return null;
}

function computeAttemptDurationMs(execution: LoopExecution, nowMs: number): number | null {
  if (!execution.started_at) return null;
  const start = Date.parse(execution.started_at);
  const end = execution.ended_at ? Date.parse(execution.ended_at) : nowMs;
  const delta = end - start;
  return Number.isFinite(delta) ? Math.max(0, delta) : null;
}

function AttemptSessionRow({
  sessionId,
  sessionGone,
}: {
  sessionId: string;
  sessionGone: boolean;
}) {
  return (
    <PropertyRow label="Session">
      {sessionGone ? (
        <Pill data-testid="loop-execution-session-gone" tone="neutral">
          <CircleSlash aria-hidden="true" className="size-3" />
          Session no longer available
        </Pill>
      ) : (
        <Link
          className="inline-flex items-center gap-1 text-form-label text-subtle hover:text-fg-strong"
          data-testid="loop-execution-session-link"
          params={{ id: sessionId }}
          to="/session/$id"
        >
          Open session
          <ArrowUpRight aria-hidden="true" className="size-3" />
        </Link>
      )}
    </PropertyRow>
  );
}

function AttemptFacts({
  execution,
  sessionGone,
  nowMs,
}: {
  execution: LoopExecution;
  sessionGone: boolean;
  nowMs: number;
}) {
  const sessionId = execution.session_id?.trim() || null;
  const durationMs = computeAttemptDurationMs(execution, nowMs);
  const ended = Boolean(execution.ended_at);

  return (
    <div className="flex flex-col" data-testid="loop-execution-facts">
      {sessionId !== null ? (
        <AttemptSessionRow sessionGone={sessionGone} sessionId={sessionId} />
      ) : null}
      {execution.started_at ? (
        <PropertyRow label="Started" mono>
          <Time iso={execution.started_at} />
        </PropertyRow>
      ) : (
        <PropertyRow label="Waiting since" mono>
          <Time iso={execution.queued_at} />
        </PropertyRow>
      )}
      {execution.ended_at ? (
        <PropertyRow label="Ended" mono>
          <Time iso={execution.ended_at} />
        </PropertyRow>
      ) : null}
      {durationMs !== null ? (
        <PropertyRow label={ended ? "Took" : "Running for"} mono>
          {formatDuration(durationMs)}
        </PropertyRow>
      ) : null}
      {execution.started_at ? (
        <PropertyRow label={ended ? "Tokens" : "Tokens so far"} mono>
          {formatTokenCount(execution.tokens_used)}
        </PropertyRow>
      ) : null}
    </div>
  );
}

function selectSheetExecution(
  executions: readonly LoopExecution[],
  selectedId: string | null,
  total: number
) {
  const supersededBy = buildSupersededByMap(executions);
  const selected =
    (selectedId ? executions.find(entry => entry.id === selectedId) : undefined) ??
    executions[0] ??
    null;
  const effectiveTotal = Math.max(total, executions.length);
  const several = effectiveTotal > 1;
  const displayStatus = selected
    ? executionDisplayStatus(selected.status, supersededBy.has(selected.id))
    : null;
  return { supersededBy, selected, effectiveTotal, several, displayStatus };
}

function ExecutionSheetBody({
  executions,
  selected,
  displayStatus,
  supersededBy,
  effectiveTotal,
  several,
  stepName,
  listPending,
  listError,
  onRetryList,
  hasMore,
  isLoadingMore,
  onLoadMore,
  onSelect,
  sessionGone,
  nowMs,
  result,
}: Pick<
  LoopExecutionSheetViewProps,
  "executions" | "stepName" | "onRetryList" | "onLoadMore" | "onSelect" | "nowMs" | "result"
> & {
  selected: LoopExecution | null;
  displayStatus: LoopExecutionDisplayStatus | null;
  supersededBy: Map<string, { id: string; attempt: number }>;
  effectiveTotal: number;
  several: boolean;
  listPending: boolean;
  listError: boolean;
  hasMore: boolean;
  isLoadingMore: boolean;
  sessionGone: boolean;
}) {
  if (listPending) {
    return (
      <SkeletonRegion className="flex min-h-0 flex-1 flex-col p-4" label="Loading attempts">
        <SkeletonRows count={6} />
      </SkeletonRegion>
    );
  }
  if (listError && executions.length === 0) {
    return (
      <div className="p-5">
        <Alert data-testid="loop-execution-list-error" variant="neutral">
          <AlertTitle>Couldn&apos;t load attempts</AlertTitle>
          {onRetryList ? (
            <AlertDescription>
              <Button onClick={onRetryList} size="sm" type="button" variant="outline">
                Try again
              </Button>
            </AlertDescription>
          ) : null}
        </Alert>
      </div>
    );
  }
  if (selected === null || displayStatus === null) {
    return <Empty title="This attempt is no longer available" />;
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
              Attempt {selected.attempt}
            </span>
            <LoopNodeStateChip chip={executionStatusChip(displayStatus)} />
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
  hasMore = false,
  isLoadingMore = false,
  onLoadMore,
  sessionGone = false,
  nowMs,
  result,
}: LoopExecutionSheetViewProps) {
  const { supersededBy, selected, effectiveTotal, several, displayStatus } = selectSheetExecution(
    executions,
    selectedId,
    total
  );
  const count = !listPending && several ? ` · ${effectiveTotal} attempts` : "";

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
            Round {round}
            {count}
          </SheetDescription>
        </SheetHeader>
        <ExecutionSheetBody
          displayStatus={displayStatus}
          effectiveTotal={effectiveTotal}
          executions={executions}
          hasMore={hasMore}
          isLoadingMore={isLoadingMore}
          listError={listError}
          listPending={listPending}
          nowMs={nowMs}
          onLoadMore={onLoadMore}
          onRetryList={onRetryList}
          onSelect={onSelect}
          result={result}
          selected={selected}
          sessionGone={sessionGone}
          several={several}
          stepName={stepName}
          supersededBy={supersededBy}
        />
      </SheetContent>
    </Sheet>
  );
}
