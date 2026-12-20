import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_dialogs";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { ChevronDown, Paperclip, RefreshCw, RotateCcw, TriangleAlert } from "@compozy/ui/icons";
import {
  Button,
  Command,
  CommandDialog,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
  Kbd,
  SkeletonRegion,
  SkeletonRows,
  Spinner,
} from "@compozy/ui";
import type { SessionCheckpointItem } from "../lib/session-rewind-types";
import { CheckpointRowFileStats } from "./session-checkpoint-file-stats";

const PICKER_INPUT_RAIL_CLASS = "[&_[data-slot=command-input-group]]:px-3";
const PICKER_HEAD_CLASS = "border-b border-line pb-2";
const PICKER_LIST_CLASS = "max-h-88 px-1 pt-3 pb-3";
const LOAD_MORE_VALUE = "__load_older_checkpoints__";
const PICKER_GROUP_CLASS =
  "p-0 **:[[cmdk-group-heading]]:px-3 **:[[cmdk-group-heading]]:py-1 **:[[cmdk-group-heading]]:text-faint";

export interface SessionCheckpointPickerDialogViewProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  checkpoints: readonly SessionCheckpointItem[];
  /** Total checkpoints in the session (for volume context when known). */
  totalCount?: number;
  query: string;
  onQueryChange: (query: string) => void;
  loading?: boolean;
  /** True while input debounce or server search fetch is in flight; suspends stale row selection. */
  searching?: boolean;
  loadingMore?: boolean;
  hasMore?: boolean;
  remainingCount?: number;
  staleCursorRefreshing?: boolean;
  errorMessage?: string | null;
  onRetry?: () => void;
  onLoadMore?: () => void;
  onSelect: (checkpoint: SessionCheckpointItem) => void;
}

function formatAttachmentLabel(attachmentCount: number, locale: Locale = getLocale()): string {
  if (attachmentCount === 1) return m.session_dialogs_1_attachment({}, { locale });
  if (attachmentCount > 1)
    return m.session_dialogs_attachment_count_attachments(
      { attachment_count: attachmentCount },
      { locale }
    );
  return m.session_dialogs_attachment_placeholder({}, { locale });
}

function CheckpointRow({
  checkpoint,
  onSelect,
}: {
  checkpoint: SessionCheckpointItem;
  onSelect: () => void;
}) {
  const locale = useLocale();

  const hasText = checkpoint.promptPreview.trim().length > 0;
  return (
    <CommandItem
      className="min-h-11 gap-3 rounded-md px-3 py-2"
      data-testid={`checkpoint-picker-row-${checkpoint.checkpointIndex}`}
      forceMount
      onSelect={onSelect}
      value={checkpoint.messageId}
    >
      <span className="w-8 shrink-0 font-mono text-mono-id font-medium text-subtle tabular-nums">
        #{checkpoint.checkpointIndex}
      </span>

      <span className="flex min-w-0 flex-1 items-center gap-1.5">
        {hasText ? (
          <span className="min-w-0 truncate text-small-body text-fg">
            {checkpoint.promptPreview}
          </span>
        ) : (
          <span className="inline-flex min-w-0 items-center gap-1.5 text-small-body text-muted-foreground">
            <Paperclip aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
            <span className="truncate">
              {formatAttachmentLabel(checkpoint.attachmentCount, locale)}
            </span>
          </span>
        )}
      </span>

      <span className="ms-auto flex shrink-0 items-center gap-2.5">
        <CheckpointRowFileStats checkpoint={checkpoint} />
        <span className="w-12 text-right text-eyebrow text-subtle tabular-nums">
          {checkpoint.createdAtLabel}
        </span>
      </span>
    </CommandItem>
  );
}

function CheckpointPickerHeaderCount({
  visible,
  isFiltered,
  filteredCount,
  totalCount,
}: {
  visible: boolean;
  isFiltered: boolean;
  filteredCount: number;
  totalCount: number;
}) {
  const locale = useLocale();

  if (!visible || totalCount <= 0) return null;
  const label = isFiltered
    ? `${filteredCount} ${filteredCount === 1 ? m.session_dialogs_match({}, { locale }) : m.session_dialogs_matches({}, { locale })}`
    : `${totalCount.toLocaleString(locale)} ${totalCount === 1 ? m.session_dialogs_checkpoint({}, { locale }) : m.session_dialogs_checkpoints({}, { locale })}`;
  return <span className="shrink-0 pe-3 text-eyebrow text-subtle tabular-nums">{label}</span>;
}

function CheckpointPickerStaleBanner({ visible }: { visible: boolean }) {
  const locale = useLocale();

  if (!visible) return null;
  return (
    <div
      className="flex items-center gap-2 border-b border-line-soft bg-sunken/60 px-4 py-1.5 text-eyebrow text-muted-foreground"
      data-testid="checkpoint-picker-stale-refresh"
      role="status"
    >
      <RefreshCw aria-hidden="true" className="size-3 animate-spin text-subtle" />
      <span>
        {m.session_dialogs_checkpoints_updated_reloading_from_the_first_page({}, { locale })}
      </span>
    </div>
  );
}

function CheckpointPickerLoadMore({
  loadingMore,
  remainingCount,
  onLoadMore,
}: {
  loadingMore: boolean;
  remainingCount?: number;
  onLoadMore: () => void;
}) {
  const locale = useLocale();

  const showRemaining = !loadingMore && remainingCount !== undefined && remainingCount > 0;
  return (
    <CommandItem
      className="mt-1 min-h-10 justify-center gap-2 rounded-md border-t border-line-soft text-small-body text-muted-foreground"
      data-testid="checkpoint-picker-load-more"
      disabled={loadingMore}
      forceMount
      onSelect={onLoadMore}
      value={LOAD_MORE_VALUE}
    >
      {loadingMore ? (
        <Spinner aria-hidden="true" className="size-3.5" />
      ) : (
        <ChevronDown aria-hidden="true" className="size-3.5 text-subtle" />
      )}
      <span>
        {loadingMore
          ? m.session_dialogs_loading_older_checkpoints({}, { locale })
          : m.session_dialogs_load_older_checkpoints({}, { locale })}
      </span>
      {showRemaining ? (
        <span className="text-eyebrow text-subtle tabular-nums">
          ({remainingCount.toLocaleString(locale)} {m.session_dialogs_more({}, { locale })}
        </span>
      ) : null}
    </CommandItem>
  );
}

function CheckpointPickerLoadingState({ isSearchingOnly }: { isSearchingOnly: boolean }) {
  const locale = useLocale();

  return (
    <div className="p-3" data-testid={isSearchingOnly ? "checkpoint-picker-searching" : undefined}>
      <SkeletonRegion
        label={
          isSearchingOnly
            ? m.session_dialogs_searching_checkpoints({}, { locale })
            : m.session_dialogs_loading_checkpoints({}, { locale })
        }
      >
        <SkeletonRows
          className="gap-2"
          count={4}
          rowClassName="rounded-md bg-sunken/40 px-3 py-2.5"
        />
      </SkeletonRegion>
    </div>
  );
}

function CheckpointPickerErrorState({
  errorMessage,
  onRetry,
}: {
  errorMessage: string;
  onRetry?: () => void;
}) {
  const locale = useLocale();

  return (
    <div
      className="flex flex-col items-center gap-2.5 px-4 py-10 text-center"
      data-testid="checkpoint-picker-error"
      role="alert"
    >
      <TriangleAlert aria-hidden="true" className="size-4 text-destructive" />
      <p className="text-small-body font-medium text-fg">{errorMessage}</p>
      {onRetry ? (
        <Button onClick={onRetry} size="xs" type="button" variant="outline">
          <RefreshCw aria-hidden="true" />
          {m.session_dialogs_try_again({}, { locale })}
        </Button>
      ) : null}
    </div>
  );
}

function CheckpointPickerEmptyState({ isFiltered }: { isFiltered: boolean }) {
  const locale = useLocale();

  return (
    <CommandEmpty className="flex flex-col items-center gap-2 py-10">
      <RotateCcw aria-hidden="true" className="size-4 text-subtle" />
      <p className="text-small-body font-medium text-fg">
        {isFiltered
          ? m.session_dialogs_no_matching_checkpoints({}, { locale })
          : m.session_dialogs_nothing_to_rewind_to_yet({}, { locale })}
      </p>
      {!isFiltered ? (
        <p className="text-form-hint text-muted-foreground">
          {m.session_dialogs_send_a_message_to_create_your_first_checkpoint({}, { locale })}
        </p>
      ) : null}
    </CommandEmpty>
  );
}

function CheckpointPickerBody({
  loading,
  searching,
  errorMessage,
  checkpoints,
  isFiltered,
  hasMore,
  loadingMore,
  remainingCount,
  onRetry,
  onLoadMore,
  onSelect,
}: {
  loading: boolean;
  searching: boolean;
  errorMessage: string | null;
  checkpoints: readonly SessionCheckpointItem[];
  isFiltered: boolean;
  hasMore: boolean;
  loadingMore: boolean;
  remainingCount?: number;
  onRetry?: () => void;
  onLoadMore?: () => void;
  onSelect: (checkpoint: SessionCheckpointItem) => void;
}) {
  const locale = useLocale();

  if (loading || searching) {
    return <CheckpointPickerLoadingState isSearchingOnly={searching && (isFiltered || !loading)} />;
  }
  if (errorMessage) {
    return <CheckpointPickerErrorState errorMessage={errorMessage} onRetry={onRetry} />;
  }
  if (checkpoints.length === 0) {
    return <CheckpointPickerEmptyState isFiltered={isFiltered} />;
  }
  return (
    <CommandGroup
      className={PICKER_GROUP_CLASS}
      data-testid="checkpoint-picker-group"
      heading={
        isFiltered
          ? m.session_dialogs_matching_checkpoints({}, { locale })
          : m.session_dialogs_checkpoints_newest_first({}, { locale })
      }
    >
      {checkpoints.map(checkpoint => (
        <CheckpointRow
          checkpoint={checkpoint}
          key={checkpoint.messageId}
          onSelect={() => onSelect(checkpoint)}
        />
      ))}
      {hasMore && onLoadMore ? (
        <CheckpointPickerLoadMore
          loadingMore={loadingMore}
          onLoadMore={onLoadMore}
          remainingCount={remainingCount}
        />
      ) : null}
    </CommandGroup>
  );
}

function CheckpointPickerFooter({ showNavigation }: { showNavigation: boolean }) {
  const locale = useLocale();

  if (!showNavigation) {
    return (
      <div
        className="flex items-center justify-end border-t border-line-soft px-4 py-2 text-eyebrow text-subtle"
        data-testid="os-palette-footer"
      >
        <span className="flex items-center gap-1.5">
          <Kbd>esc</Kbd>
          {m.session_dialogs_close_2({}, { locale })}
        </span>
      </div>
    );
  }
  return (
    <div
      className="flex flex-wrap items-center gap-x-3 gap-y-1.5 border-t border-line-soft px-4 py-2 text-eyebrow text-subtle sm:gap-x-5"
      data-testid="os-palette-footer"
    >
      <span className="flex min-w-0 items-center gap-1.5">
        <Kbd>↑↓</Kbd>
        {m.session_dialogs_move({}, { locale })}
      </span>
      <span className="flex min-w-0 items-center gap-1.5">
        <Kbd>⏎</Kbd>
        {m.session_dialogs_review({}, { locale })}
      </span>
      <span className="ms-auto flex min-w-0 items-center gap-1.5">
        <Kbd>esc</Kbd>
        {m.session_dialogs_close_2({}, { locale })}
      </span>
    </div>
  );
}

/**
 * Server-side search replaces every row, so cmdk can keep the value of a row that
 * no longer exists and Enter then selects nothing. Keep the selection on a rendered
 * row and fall back to the first result.
 */
function resolvePickerSelection(
  selected: string,
  checkpoints: readonly SessionCheckpointItem[],
  showLoadMore: boolean
): string {
  if (showLoadMore && selected === LOAD_MORE_VALUE) return selected;
  if (checkpoints.some(checkpoint => checkpoint.messageId === selected)) return selected;
  return checkpoints[0]?.messageId ?? (showLoadMore ? LOAD_MORE_VALUE : "");
}

/**
 * `/rewind` and command palette checkpoint picker.
 * Filters server-side (`shouldFilter={false}`) so searching matches full prompt
 * text across 100+ turn sessions before pagination.
 */
export function SessionCheckpointPickerDialogView({
  open,
  onOpenChange,
  checkpoints,
  totalCount,
  query,
  onQueryChange,
  loading = false,
  searching = false,
  loadingMore = false,
  hasMore = false,
  remainingCount,
  staleCursorRefreshing = false,
  errorMessage = null,
  onRetry,
  onLoadMore,
  onSelect,
}: SessionCheckpointPickerDialogViewProps) {
  const locale = useLocale();

  const isFiltered = query.trim().length > 0;
  const resolvedTotal = totalCount ?? checkpoints.length;
  const showResults = !loading && !searching;
  const [selectedValue, setSelectedValue] = useState("");
  const renderedRows = showResults && !errorMessage ? checkpoints : [];
  const selection = resolvePickerSelection(
    selectedValue,
    renderedRows,
    renderedRows.length > 0 && hasMore && onLoadMore !== undefined
  );

  return (
    <CommandDialog
      className="sm:max-w-160"
      description={m.session_dialogs_pick_an_earlier_user_turn_to_preview_and({}, { locale })}
      onOpenChange={onOpenChange}
      open={open}
      title={m.session_dialogs_rewind_to_checkpoint({}, { locale })}
    >
      <Command
        className={PICKER_INPUT_RAIL_CLASS}
        data-testid="session-checkpoint-picker-dialog"
        onValueChange={setSelectedValue}
        shouldFilter={false}
        value={selection}
      >
        <div className={`${PICKER_HEAD_CLASS} flex items-center gap-2`}>
          <div className="min-w-0 flex-1">
            <CommandInput
              aria-label={m.session_dialogs_search_checkpoints({}, { locale })}
              data-testid="checkpoint-picker-search"
              onValueChange={onQueryChange}
              placeholder={m.session_dialogs_search_checkpoints_by_prompt({}, { locale })}
              value={query}
              variant="quiet"
            />
          </div>
          <CheckpointPickerHeaderCount
            filteredCount={checkpoints.length}
            isFiltered={isFiltered}
            totalCount={resolvedTotal}
            visible={showResults}
          />
        </div>

        <CheckpointPickerStaleBanner visible={staleCursorRefreshing} />

        <CommandList className={PICKER_LIST_CLASS}>
          <CheckpointPickerBody
            checkpoints={checkpoints}
            errorMessage={errorMessage}
            hasMore={hasMore}
            isFiltered={isFiltered}
            loading={loading}
            loadingMore={loadingMore}
            onLoadMore={onLoadMore}
            onRetry={onRetry}
            onSelect={onSelect}
            remainingCount={remainingCount}
            searching={searching}
          />
        </CommandList>

        <CheckpointPickerFooter showNavigation={showResults && checkpoints.length > 0} />
      </Command>
    </CommandDialog>
  );
}
