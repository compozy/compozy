/**
 * Pure presentation view for `SessionCheckpointPickerDialog` (`_uiux.md` S3).
 * Uses the same `@compozy/ui` `CommandDialog` + `OsPaletteFooter` grammar as
 * the CompozyOS command palette, with server-side search semantics and
 * incremental pagination for 100+ turn sessions.
 */
import { ChevronDown, Paperclip, RotateCcw } from "@compozy/ui/icons";

import {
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
} from "@compozy/ui";

import { OsPaletteFooter } from "@/systems/os/components/os-palette-footer";
import {
  paletteGroupClass,
  paletteHeadClass,
  paletteInputRailClass,
  paletteListClass,
} from "@/systems/os/lib/palette-view-inset";

import type { SessionCheckpointItem } from "./rewind-types";

export interface SessionCheckpointPickerDialogViewProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  checkpoints: readonly SessionCheckpointItem[];
  /** Total checkpoints in the session (for volume context such as 112 checkpoints). */
  totalCount?: number;
  query: string;
  onQueryChange: (query: string) => void;
  loading?: boolean;
  hasMore?: boolean;
  remainingCount?: number;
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
      : `[${checkpoint.attachmentCount} attachments]`;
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
  hasMore = false,
  remainingCount,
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
      <Command className={paletteInputRailClass} shouldFilter={false}>
        <div className={`${paletteHeadClass} flex items-center gap-2`}>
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
          {!loading && resolvedTotal > 0 ? (
            <span className="shrink-0 pe-3 text-eyebrow text-subtle tabular-nums">
              {isFiltered
                ? `${checkpoints.length} ${checkpoints.length === 1 ? "match" : "matches"}`
                : `${resolvedTotal.toLocaleString("en-US")} checkpoints`}
            </span>
          ) : null}
        </div>

        <CommandList className={`${paletteListClass} max-h-88`}>
          {loading ? (
            <div className="p-3">
              <SkeletonRegion label="Loading checkpoints">
                <SkeletonRows
                  className="gap-2"
                  count={4}
                  rowClassName="rounded-md bg-sunken/40 px-3 py-2.5"
                />
              </SkeletonRegion>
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
              className={paletteGroupClass}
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
                  forceMount
                  onSelect={onLoadMore}
                  value="__load_older_checkpoints__"
                >
                  <ChevronDown aria-hidden="true" className="size-3.5 text-subtle" />
                  <span>Load older checkpoints</span>
                  {remainingCount && remainingCount > 0 ? (
                    <span className="text-eyebrow text-subtle tabular-nums">
                      ({remainingCount.toLocaleString("en-US")} more)
                    </span>
                  ) : null}
                </CommandItem>
              ) : null}
            </CommandGroup>
          )}
        </CommandList>

        {checkpoints.length > 0 ? (
          <OsPaletteFooter enterHint="review" />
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
