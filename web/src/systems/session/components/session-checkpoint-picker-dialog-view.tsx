/**
 * Pure presentation view for `SessionCheckpointPickerDialog` (`_uiux.md` S3).
 * Promoted from the approved prototype using `@compozy/ui` `CommandDialog`
 * grammar with server-side search (`shouldFilter={false}`) and incremental
 * pagination for 100+ turn sessions.
 */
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
  Pill,
  SkeletonRegion,
  SkeletonRows,
  Spinner,
} from "@compozy/ui";

import type { SessionCheckpointItem } from "../lib/session-rewind-types";

const PICKER_INPUT_RAIL_CLASS = "[&_[data-slot=command-input-group]]:px-3";
const PICKER_HEAD_CLASS = "border-b border-line pb-2";
const PICKER_LIST_CLASS = "max-h-88 px-1 pt-3 pb-3";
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

function CheckpointRow({
  checkpoint,
  onSelect,
}: {
  checkpoint: SessionCheckpointItem;
  onSelect: () => void;
}) {
  const hasText = checkpoint.promptPreview.trim().length > 0;
  const attachmentLabel =
    checkpoint.attachmentCount === 1
      ? "[1 attachment]"
      : checkpoint.attachmentCount > 1
        ? `[${checkpoint.attachmentCount} attachments]`
        : "[Attachment]";
  const hasFileDiff = checkpoint.fileState === "ready" && checkpoint.filesChanged > 0;
  const fileCountLabel =
    checkpoint.filesChanged === 1 ? "1 file" : `${checkpoint.filesChanged} files`;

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
            <span className="truncate">{attachmentLabel}</span>
          </span>
        )}
      </span>

      <span className="ms-auto flex shrink-0 items-center gap-2.5">
        {hasFileDiff ? (
          <>
            <Pill className="tabular-nums" size="xs" tone="neutral">
              {fileCountLabel}
            </Pill>
            <span className="hidden items-center gap-1 font-mono text-transcript-caption tabular-nums sm:inline-flex">
              {checkpoint.insertions > 0 ? (
                <span className="font-medium text-success">+{checkpoint.insertions}</span>
              ) : null}
              {checkpoint.deletions > 0 ? (
                <span className="font-medium text-destructive">−{checkpoint.deletions}</span>
              ) : null}
            </span>
          </>
        ) : checkpoint.fileState !== "ready" ? (
          <span className="text-eyebrow text-subtle">Conversation only</span>
        ) : (
          <span className="text-eyebrow text-faint tabular-nums">0 files</span>
        )}

        <span className="w-12 text-right text-eyebrow text-subtle tabular-nums">
          {checkpoint.createdAtLabel}
        </span>
      </span>
    </CommandItem>
  );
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
  const normalizedQuery = query.trim();
  const isFiltered = normalizedQuery.length > 0;
  const resolvedTotal = totalCount ?? checkpoints.length;

  return (
    <CommandDialog
      className="sm:max-w-160"
      description="Pick an earlier user turn to preview and rewind this session."
      onOpenChange={onOpenChange}
      open={open}
      title="Rewind to checkpoint"
    >
      <Command
        className={PICKER_INPUT_RAIL_CLASS}
        data-testid="session-checkpoint-picker-dialog"
        shouldFilter={false}
      >
        <div className={`${PICKER_HEAD_CLASS} flex items-center gap-2`}>
          <div className="min-w-0 flex-1">
            <CommandInput
              aria-label="Search checkpoints"
              data-testid="checkpoint-picker-search"
              onValueChange={onQueryChange}
              placeholder="Search checkpoints by prompt…"
              value={query}
              variant="quiet"
            />
          </div>
          {!loading && !searching && resolvedTotal > 0 ? (
            <span className="shrink-0 pe-3 text-eyebrow text-subtle tabular-nums">
              {isFiltered
                ? `${checkpoints.length} ${checkpoints.length === 1 ? "match" : "matches"}`
                : `${resolvedTotal.toLocaleString("en-US")} ${resolvedTotal === 1 ? "checkpoint" : "checkpoints"}`}
            </span>
          ) : null}
        </div>

        {staleCursorRefreshing ? (
          <div
            className="flex items-center gap-2 border-b border-line-soft bg-sunken/60 px-4 py-1.5 text-eyebrow text-muted-foreground"
            data-testid="checkpoint-picker-stale-refresh"
            role="status"
          >
            <RefreshCw aria-hidden="true" className="size-3 animate-spin text-subtle" />
            <span>Checkpoints updated. Reloading from the first page…</span>
          </div>
        ) : null}

        <CommandList className={PICKER_LIST_CLASS}>
          {loading || searching ? (
            <div className="p-3" data-testid={searching && !loading ? "checkpoint-picker-searching" : undefined}>
              <SkeletonRegion label={searching && !loading ? "Searching checkpoints" : "Loading checkpoints"}>
                <SkeletonRows
                  className="gap-2"
                  count={4}
                  rowClassName="rounded-md bg-sunken/40 px-3 py-2.5"
                />
              </SkeletonRegion>
            </div>
          ) : errorMessage ? (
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
                  Try again
                </Button>
              ) : null}
            </div>
          ) : checkpoints.length === 0 ? (
            <CommandEmpty className="flex flex-col items-center gap-2 py-10">
              <RotateCcw aria-hidden="true" className="size-4 text-subtle" />
              <p className="text-small-body font-medium text-fg">
                {isFiltered ? "No matching checkpoints." : "Nothing to rewind to yet."}
              </p>
              {!isFiltered ? (
                <p className="text-form-hint text-muted-foreground">
                  Send a message to create your first checkpoint.
                </p>
              ) : null}
            </CommandEmpty>
          ) : (
            <CommandGroup
              className={PICKER_GROUP_CLASS}
              data-testid="checkpoint-picker-group"
              heading={isFiltered ? "Matching checkpoints" : "Checkpoints · newest first"}
            >
              {checkpoints.map(checkpoint => (
                <CheckpointRow
                  checkpoint={checkpoint}
                  key={checkpoint.messageId}
                  onSelect={() => onSelect(checkpoint)}
                />
              ))}

              {hasMore && onLoadMore ? (
                <CommandItem
                  className="mt-1 min-h-10 justify-center gap-2 rounded-md border-t border-line-soft text-small-body text-muted-foreground"
                  data-testid="checkpoint-picker-load-more"
                  disabled={loadingMore}
                  forceMount
                  onSelect={onLoadMore}
                  value="__load_older_checkpoints__"
                >
                  {loadingMore ? (
                    <Spinner aria-hidden="true" className="size-3.5" />
                  ) : (
                    <ChevronDown aria-hidden="true" className="size-3.5 text-subtle" />
                  )}
                  <span>{loadingMore ? "Loading older checkpoints…" : "Load older checkpoints"}</span>
                  {!loadingMore && remainingCount && remainingCount > 0 ? (
                    <span className="text-eyebrow text-subtle tabular-nums">
                      ({remainingCount.toLocaleString("en-US")} more)
                    </span>
                  ) : null}
                </CommandItem>
              ) : null}
            </CommandGroup>
          )}
        </CommandList>

        {!loading && !searching && checkpoints.length > 0 ? (
          <div
            className="flex flex-wrap items-center gap-x-3 gap-y-1.5 border-t border-line-soft px-4 py-2 text-eyebrow text-subtle sm:gap-x-5"
            data-testid="os-palette-footer"
          >
            <span className="flex min-w-0 items-center gap-1.5">
              <Kbd>↑↓</Kbd>
              move
            </span>
            <span className="flex min-w-0 items-center gap-1.5">
              <Kbd>⏎</Kbd>
              review
            </span>
            <span className="ms-auto flex min-w-0 items-center gap-1.5">
              <Kbd>esc</Kbd>
              close
            </span>
          </div>
        ) : (
          <div
            className="flex items-center justify-end border-t border-line-soft px-4 py-2 text-eyebrow text-subtle"
            data-testid="os-palette-footer"
          >
            <span className="flex items-center gap-1.5">
              <Kbd>esc</Kbd>
              close
            </span>
          </div>
        )}
      </Command>
    </CommandDialog>
  );
}
