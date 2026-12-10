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

function resolveSaveProgress(bytesWritten: number, totalBytes: number | null) {
  if (totalBytes && totalBytes > 0) {
    return {
      max: totalBytes,
      value: Math.min(bytesWritten, totalBytes),
      label: `${formatExecutionBytes(bytesWritten)} of ${formatExecutionBytes(totalBytes)}`,
    };
  }
  return {
    max: 100,
    value: 0,
    label: formatExecutionBytes(bytesWritten),
  };
}

function SavingFooterBar({
  bytesWritten,
  totalBytes,
  onCancelSave,
}: {
  bytesWritten: number;
  totalBytes: number | null;
  onCancelSave: () => void;
}) {
  const progress = resolveSaveProgress(bytesWritten, totalBytes);
  return (
    <>
      <Progress className="min-w-0 flex-1" max={progress.max} tone="brand" value={progress.value}>
        <ProgressLabel className="font-normal text-subtle">Saving to file</ProgressLabel>
        <ProgressValue>{() => progress.label}</ProgressValue>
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

function IdleFooterBar({
  fileName,
  shownBytes,
  totalBytes,
  eof,
  isLoadingNextPage,
  onLoadNextPage,
  onSaveToFile,
}: Pick<
  LoopExecutionResultProps,
  | "fileName"
  | "shownBytes"
  | "totalBytes"
  | "eof"
  | "isLoadingNextPage"
  | "onLoadNextPage"
  | "onSaveToFile"
>) {
  const rangeText = eof
    ? formatExecutionBytes(totalBytes)
    : `Showing ${formatExecutionBytes(shownBytes)} of ${formatExecutionBytes(totalBytes)}`;
  const nextLabel = isLoadingNextPage
    ? "Loading…"
    : `Show the next ${formatExecutionBytes(RESULT_PAGE_BYTES)}`;

  return (
    <>
      <span className="min-w-0" data-testid="loop-execution-result-range">
        {rangeText}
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
            {nextLabel}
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

function ResultFooterBar(
  props: Pick<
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
  >
) {
  const { saveState, fileName, onSaveToFile, onCancelSave } = props;

  if (saveState.status === "saving") {
    return (
      <SavingFooterBar
        bytesWritten={saveState.bytesWritten}
        onCancelSave={onCancelSave}
        totalBytes={saveState.totalBytes}
      />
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
    const message = saveState.partialSaved
      ? `Saving stopped at ${formatExecutionBytes(saveState.bytesWritten)}, so ${saveState.fileName} isn't complete.`
      : `Couldn't save ${saveState.fileName}: ${saveState.error}`;
    return (
      <>
        <span
          className="min-w-0 text-attn"
          data-testid="loop-execution-save-incomplete"
          role="alert"
        >
          {message}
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
    <IdleFooterBar
      eof={props.eof}
      fileName={fileName}
      isLoadingNextPage={props.isLoadingNextPage}
      onLoadNextPage={props.onLoadNextPage}
      onSaveToFile={onSaveToFile}
      shownBytes={props.shownBytes}
      totalBytes={props.totalBytes}
    />
  );
}

function ResultContentView(props: LoopExecutionResultProps) {
  const { displayStatus, hasResult, isLoading, isError, totalBytes, text, eof, onRetry } = props;

  if (!hasResult) {
    return (
      <p className="text-small-body text-muted-foreground" data-testid="loop-execution-no-result">
        {executionResultAbsentNote(displayStatus)}
      </p>
    );
  }
  if (isLoading) {
    return (
      <SkeletonRegion label="Loading result">
        <Skeleton className="h-48 w-full rounded-lg" />
      </SkeletonRegion>
    );
  }
  if (isError) {
    return (
      <Alert data-testid="loop-execution-result-error" variant="neutral">
        <AlertTitle>This result couldn&apos;t be read</AlertTitle>
        <AlertDescription>
          <Button onClick={onRetry} size="sm" type="button" variant="outline">
            Try again
          </Button>
        </AlertDescription>
      </Alert>
    );
  }
  if (totalBytes === 0 && text === "") {
    return (
      <p className="text-small-body text-muted-foreground" data-testid="loop-execution-no-result">
        {executionResultAbsentNote(displayStatus)}
      </p>
    );
  }

  const language = executionResultLanguage(text, eof);
  const showFooter = totalBytes > 0 || !eof;
  return (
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
            fileName={props.fileName}
            isLoadingNextPage={props.isLoadingNextPage}
            onCancelSave={props.onCancelSave}
            onLoadNextPage={props.onLoadNextPage}
            onSaveToFile={props.onSaveToFile}
            saveState={props.saveState}
            shownBytes={props.shownBytes}
            totalBytes={totalBytes}
          />
        </div>
      ) : null}
    </>
  );
}

function shouldShowSizeHeader(props: LoopExecutionResultProps): boolean {
  return props.hasResult && !props.isLoading && !props.isError && props.totalBytes > 0;
}

/**
 * Exact byte-paged result viewer for one Loop execution.
 *
 * Paging decodes UTF-8 across 64 KiB page edges, copy states `"Copy what's shown"`
 * while more pages remain unread, and Save to file streams every page to disk.
 */
export function LoopExecutionResult(props: LoopExecutionResultProps) {
  return (
    <section className="flex flex-col gap-2" data-testid="loop-execution-result-section">
      <div className="flex items-baseline justify-between gap-3">
        <Eyebrow>Result</Eyebrow>
        {shouldShowSizeHeader(props) ? (
          <span className="font-mono text-mono-id text-faint">
            {formatExecutionBytes(props.totalBytes)}
          </span>
        ) : null}
      </div>
      <ResultContentView {...props} />
    </section>
  );
}
