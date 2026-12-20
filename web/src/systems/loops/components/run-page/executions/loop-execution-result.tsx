import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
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

function resolveSaveProgress(
  bytesWritten: number,
  totalBytes: number | null,
  locale = getLocale()
) {
  if (totalBytes && totalBytes > 0) {
    return {
      max: totalBytes,
      value: Math.min(bytesWritten, totalBytes),
      label: m.loops_value_of_value2(
        {
          value: formatExecutionBytes(bytesWritten, locale),
          value2: formatExecutionBytes(totalBytes, locale),
        },
        { locale }
      ),
    };
  }
  return {
    max: 100,
    value: 0,
    label: formatExecutionBytes(bytesWritten, locale),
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
  const locale = useLocale();

  const progress = resolveSaveProgress(bytesWritten, totalBytes, locale);
  return (
    <>
      <Progress className="min-w-0 flex-1" max={progress.max} tone="brand" value={progress.value}>
        <ProgressLabel className="font-normal text-subtle">
          {m.loops_saving_to_file({}, { locale })}
        </ProgressLabel>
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
        {m.loops_cancel_2({}, { locale })}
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
  const locale = useLocale();

  const rangeText = eof
    ? formatExecutionBytes(totalBytes, locale)
    : m.loops_showing_value_of_value2(
        {
          value: formatExecutionBytes(shownBytes, locale),
          value2: formatExecutionBytes(totalBytes, locale),
        },
        { locale }
      );
  const nextLabel = isLoadingNextPage
    ? m.loops_loading({}, { locale })
    : m.loops_show_the_next_value(
        { value: formatExecutionBytes(RESULT_PAGE_BYTES, locale) },
        { locale }
      );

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
          {m.loops_save_to_file({}, { locale })}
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
  const locale = useLocale();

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
          <span className="truncate">
            {m.loops_saved({}, { locale })} {saveState.fileName}
          </span>
        </span>
        <span className="shrink-0 font-mono text-mono-id text-faint">
          {formatExecutionBytes(saveState.bytesWritten, locale)}
        </span>
      </>
    );
  }

  if (saveState.status === "incomplete") {
    const message = saveState.partialSaved
      ? m.loops_saving_stopped_at_value_so_filename_isnt_complete(
          {
            value: formatExecutionBytes(saveState.bytesWritten, locale),
            fileName: saveState.fileName,
          },
          { locale }
        )
      : m.loops_couldnt_save_filename_error(
          { fileName: saveState.fileName, error: saveState.error },
          { locale }
        );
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
          {m.loops_try_again({}, { locale })}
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
  const locale = useLocale();

  const { displayStatus, hasResult, isLoading, isError, totalBytes, text, eof, onRetry } = props;

  if (!hasResult) {
    return (
      <p className="text-small-body text-muted-foreground" data-testid="loop-execution-no-result">
        {executionResultAbsentNote(displayStatus, locale)}
      </p>
    );
  }
  if (isLoading) {
    return (
      <SkeletonRegion label={m.loops_loading_result({}, { locale })}>
        <Skeleton className="h-48 w-full rounded-lg" />
      </SkeletonRegion>
    );
  }
  if (isError) {
    return (
      <Alert data-testid="loop-execution-result-error" variant="neutral">
        <AlertTitle>{m.loops_this_result_couldnt_be_read({}, { locale })}</AlertTitle>
        <AlertDescription>
          <Button onClick={onRetry} size="sm" type="button" variant="outline">
            {m.loops_try_again({}, { locale })}
          </Button>
        </AlertDescription>
      </Alert>
    );
  }
  if (totalBytes === 0 && text === "") {
    return (
      <p className="text-small-body text-muted-foreground" data-testid="loop-execution-no-result">
        {executionResultAbsentNote(displayStatus, locale)}
      </p>
    );
  }

  const language = executionResultLanguage(text, eof);
  const showFooter = totalBytes > 0 || !eof;
  return (
    <>
      <CodeBlock
        code={text}
        copyLabel={eof ? undefined : m.loops_copy_whats_shown({}, { locale })}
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
  const locale = useLocale();

  return (
    <section className="flex flex-col gap-2" data-testid="loop-execution-result-section">
      <div className="flex items-baseline justify-between gap-3">
        <Eyebrow>{m.loops_result({}, { locale })}</Eyebrow>
        {shouldShowSizeHeader(props) ? (
          <span className="font-mono text-mono-id text-faint">
            {formatExecutionBytes(props.totalBytes, locale)}
          </span>
        ) : null}
      </div>
      <ResultContentView {...props} />
    </section>
  );
}
