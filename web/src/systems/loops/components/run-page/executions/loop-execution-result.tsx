import { Check } from "@compozy/ui/icons";

import {
  Alert,
  AlertDescription,
  AlertTitle,
  Button,
  CodeBlock,
  Eyebrow,
  Progress,
  ProgressLabel,
  ProgressValue,
  Skeleton,
  SkeletonRegion,
} from "@compozy/ui";

import type { LoopExecutionResultSaveState } from "../../../hooks/use-loop-executions";
import { RESULT_PAGE_BYTES } from "../../../lib/loop-execution-result";
import {
  executionResultAbsentNote,
  executionResultLanguage,
  formatExecutionBytes,
  type LoopExecutionDisplayStatus,
} from "../../../lib/loop-execution-view";

export interface LoopExecutionResultProps {
  displayStatus: LoopExecutionDisplayStatus;
  hasResult: boolean;
  fileName: string;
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
}

function ResultFooterBar({
  fileName,
  shownBytes,
  totalBytes,
  eof,
  isLoadingNextPage,
  saveState,
  onLoadNextPage,
  onSaveToFile,
  onCancelSave,
}: Pick<
  LoopExecutionResultProps,
  | "fileName"
  | "shownBytes"
  | "totalBytes"
  | "eof"
  | "isLoadingNextPage"
  | "saveState"
  | "onLoadNextPage"
  | "onSaveToFile"
  | "onCancelSave"
>) {
  if (saveState.status === "saving") {
    const max = saveState.totalBytes && saveState.totalBytes > 0 ? saveState.totalBytes : 100;
    const value =
      saveState.totalBytes && saveState.totalBytes > 0
        ? Math.min(saveState.bytesWritten, saveState.totalBytes)
        : 0;
    return (
      <>
        <Progress className="min-w-0 flex-1" max={max} tone="brand" value={value}>
          <ProgressLabel className="font-normal text-subtle">Saving to file</ProgressLabel>
          <ProgressValue>
            {() =>
              saveState.totalBytes
                ? `${formatExecutionBytes(saveState.bytesWritten)} of ${formatExecutionBytes(saveState.totalBytes)}`
                : formatExecutionBytes(saveState.bytesWritten)
            }
          </ProgressValue>
        </Progress>
        <Button
          className="shrink-0"
          data-testid="loop-execution-save-cancel"
          onClick={onCancelSave}
          size="sm"
          type="button"
          variant="ghost"
        >
          Cancel
        </Button>
      </>
    );
  }

  if (saveState.status === "saved") {
    return (
      <>
        <span
          className="flex min-w-0 items-center gap-1.5"
          data-testid="loop-execution-save-complete"
        >
          <Check aria-hidden="true" className="size-3.5 shrink-0 text-success" />
          <span className="truncate">Saved {saveState.fileName}</span>
        </span>
        <span className="shrink-0 font-mono text-mono-id text-faint">
          {formatExecutionBytes(saveState.bytesWritten)}
        </span>
      </>
    );
  }

  if (saveState.status === "incomplete") {
    return (
      <>
        <span
          className="min-w-0 text-attn"
          data-testid="loop-execution-save-incomplete"
          role="alert"
        >
          {saveState.partialSaved
            ? `Saving stopped at ${formatExecutionBytes(saveState.bytesWritten)}, so ${saveState.fileName} isn't complete.`
            : `Couldn't save ${saveState.fileName}: ${saveState.error}`}
        </span>
        <Button
          className="shrink-0"
          data-testid="loop-execution-save-retry"
          onClick={() => onSaveToFile(fileName)}
          size="sm"
          type="button"
          variant="outline"
        >
          Try again
        </Button>
      </>
    );
  }

  return (
    <>
      <span className="min-w-0" data-testid="loop-execution-result-range">
        {eof
          ? formatExecutionBytes(totalBytes)
          : `Showing ${formatExecutionBytes(shownBytes)} of ${formatExecutionBytes(totalBytes)}`}
      </span>
      <span className="flex shrink-0 items-center gap-2">
        {!eof ? (
          <Button
            data-testid="loop-execution-result-next"
            disabled={isLoadingNextPage}
            onClick={onLoadNextPage}
            size="sm"
            type="button"
            variant="ghost"
          >
            {isLoadingNextPage
              ? "Loading…"
              : `Show the next ${formatExecutionBytes(RESULT_PAGE_BYTES)}`}
          </Button>
        ) : null}
        <Button
          data-testid="loop-execution-save-result"
          onClick={() => onSaveToFile(fileName)}
          size="sm"
          type="button"
          variant="outline"
        >
          Save to file
        </Button>
      </span>
    </>
  );
}

/**
 * Exact byte-paged result viewer for one Loop execution.
 *
 * Paging decodes UTF-8 across 64 KiB page edges, copy states `"Copy what's shown"`
 * while more pages remain unread, and Save to file streams every page to disk.
 */
export function LoopExecutionResult({
  displayStatus,
  hasResult,
  fileName,
  text,
  shownBytes,
  totalBytes,
  eof,
  isLoading,
  isLoadingNextPage,
  isError,
  onLoadNextPage,
  onRetry,
  saveState,
  onSaveToFile,
  onCancelSave,
}: LoopExecutionResultProps) {
  const language = executionResultLanguage(text, eof);
  const showFooter = hasResult && !isLoading && !isError && (totalBytes > 0 || !eof);
  return (
    <section className="flex flex-col gap-2" data-testid="loop-execution-result-section">
      <div className="flex items-baseline justify-between gap-3">
        <Eyebrow>Result</Eyebrow>
        {hasResult && !isLoading && !isError && totalBytes > 0 ? (
          <span className="font-mono text-mono-id text-faint">
            {formatExecutionBytes(totalBytes)}
          </span>
        ) : null}
      </div>
      {!hasResult ? (
        <p className="text-small-body text-muted-foreground" data-testid="loop-execution-no-result">
          {executionResultAbsentNote(displayStatus)}
        </p>
      ) : isLoading ? (
        <SkeletonRegion label="Loading result">
          <Skeleton className="h-48 w-full rounded-lg" />
        </SkeletonRegion>
      ) : isError ? (
        <Alert data-testid="loop-execution-result-error" variant="neutral">
          <AlertTitle>This result couldn&apos;t be read</AlertTitle>
          <AlertDescription>
            <Button onClick={onRetry} size="sm" type="button" variant="outline">
              Try again
            </Button>
          </AlertDescription>
        </Alert>
      ) : totalBytes === 0 && text === "" ? (
        <p className="text-small-body text-muted-foreground" data-testid="loop-execution-no-result">
          {executionResultAbsentNote(displayStatus)}
        </p>
      ) : (
        <>
          <CodeBlock
            code={text}
            copyLabel={eof ? undefined : "Copy what's shown"}
            data-testid="loop-execution-result-code"
            density="compact"
            language={language}
          />
          {showFooter ? (
            <div
              className="sticky bottom-0 -mx-5 flex min-h-12 items-center justify-between gap-3 border-t border-line-soft bg-popover px-5 py-2.5 text-form-hint text-subtle"
              data-testid="loop-execution-result-paging"
            >
              <ResultFooterBar
                eof={eof}
                fileName={fileName}
                isLoadingNextPage={isLoadingNextPage}
                onCancelSave={onCancelSave}
                onLoadNextPage={onLoadNextPage}
                onSaveToFile={onSaveToFile}
                saveState={saveState}
                shownBytes={shownBytes}
                totalBytes={totalBytes}
              />
            </div>
          ) : null}
        </>
      )}
    </section>
  );
}
