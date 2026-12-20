import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_dialogs";
import { useLocale } from "@compozy/i18n/react";
/**
 * Shared sub-blocks for `SessionRewindDialogView`: target prompt quote,
 * affected file list with 200+ file pagination, and loading skeleton (`_uiux.md` S2).
 */
import { Paperclip } from "@compozy/ui/icons";

import {
  Button,
  cn,
  Eyebrow,
  HelpTip,
  Pill,
  ScrollArea,
  Skeleton,
  SkeletonRegion,
  SkeletonRows,
  SkeletonText,
  Spinner,
} from "@compozy/ui";

import type {
  RewindFileAction,
  RewindFileChange,
  SessionRewindPreview,
} from "../lib/session-rewind-types";

export { RewindErrorAlert, RewindRecoveryPanel } from "./session-rewind-dialog-alerts";

function splitPath(path: string): { dir: string; name: string } {
  const index = path.lastIndexOf("/");
  if (index < 0) return { dir: "", name: path };
  return { dir: path.slice(0, index + 1), name: path.slice(index + 1) };
}

const FILE_ACTION_META = (
  locale: Locale
): Record<RewindFileAction, { label: string; className: string }> => ({
  modified: {
    get label() {
      return m.session_dialogs_modified({}, { locale });
    },
    className: "text-muted-foreground",
  },
  deleted: {
    get label() {
      return m.session_dialogs_delete({}, { locale });
    },
    className: "text-destructive",
  },
  created: {
    get label() {
      return m.session_dialogs_restore({}, { locale });
    },
    className: "text-success",
  },
});

export function RewindTargetQuote({
  checkpointIndex,
  createdAtLabel,
  promptPreview,
  attachmentCount,
}: {
  checkpointIndex?: number;
  createdAtLabel: string;
  promptPreview: string;
  attachmentCount: number;
}) {
  const locale = useLocale();

  const hasText = promptPreview.trim().length > 0;
  const attachmentLabel =
    attachmentCount === 1
      ? m.session_dialogs_1_attachment({}, { locale })
      : attachmentCount > 1
        ? m.session_dialogs_attachment_count_attachments(
            { attachment_count: attachmentCount },
            { locale }
          )
        : "[Attachment]";
  const showIndex = checkpointIndex !== undefined && checkpointIndex > 0;
  const showTime = createdAtLabel.trim().length > 0;

  return (
    <div
      className="flex flex-col gap-1.5 rounded-lg bg-sunken px-3.5 py-3"
      data-testid="rewind-target-quote"
    >
      <div className="flex items-center gap-2 text-eyebrow text-subtle">
        {showIndex ? (
          <span className="font-mono font-medium text-muted-foreground tabular-nums">
            #{checkpointIndex}
          </span>
        ) : null}
        {showIndex && showTime ? (
          <span aria-hidden="true" className="text-faint">
            ·
          </span>
        ) : null}
        {showTime ? <span className="tabular-nums">{createdAtLabel}</span> : null}
        <span className="ms-auto text-faint">
          {m.session_dialogs_rewind_to_before_this_message({}, { locale })}
        </span>
      </div>
      {hasText ? (
        <p className="line-clamp-2 text-small-body leading-relaxed text-fg">{promptPreview}</p>
      ) : (
        <p className="inline-flex items-center gap-1.5 text-small-body text-muted-foreground">
          <Paperclip aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
          <span>{attachmentLabel}</span>
        </p>
      )}
    </div>
  );
}

function RewindFileRow({ file }: { file: RewindFileChange }) {
  const locale = useLocale();

  const { dir, name } = splitPath(file.path);
  const actionMeta = FILE_ACTION_META(locale)[file.action];
  const insertions = file.insertions ?? 0;
  const deletions = file.deletions ?? 0;
  return (
    <li className="flex min-h-10 min-w-0 items-center gap-3 px-3 py-2 text-small-body">
      <span className="min-w-0 flex-1 truncate font-mono text-transcript-caption">
        {dir ? <span className="text-subtle">{dir}</span> : null}
        <span className="font-medium text-fg">{name}</span>
      </span>
      <span className={cn("shrink-0 text-eyebrow font-medium", actionMeta.className)}>
        {actionMeta.label}
      </span>
      <span className="flex w-18 shrink-0 items-center justify-end gap-1.5 font-mono text-transcript-caption tabular-nums">
        {insertions > 0 ? <span className="font-medium text-success">+{insertions}</span> : null}
        {deletions > 0 ? <span className="font-medium text-destructive">−{deletions}</span> : null}
      </span>
    </li>
  );
}

export function RewindFilesSection({
  preview,
  allFilesLoaded,
  loadingRemainingFiles = false,
  onLoadRemainingFiles,
}: {
  preview: SessionRewindPreview;
  allFilesLoaded: boolean;
  loadingRemainingFiles?: boolean;
  onLoadRemainingFiles?: () => void;
}) {
  const locale = useLocale();

  const loadedFiles =
    allFilesLoaded && preview.remainingFiles
      ? [...preview.filesToRestore, ...preview.remainingFiles]
      : preview.filesToRestore;
  const truncatedPending = preview.filesTruncated && !allFilesLoaded;
  const loadedCount = truncatedPending ? loadedFiles.length : preview.totalFilesToRestore;
  const totalInsertions = loadedFiles.reduce((sum, file) => sum + (file.insertions ?? 0), 0);
  const totalDeletions = loadedFiles.reduce((sum, file) => sum + (file.deletions ?? 0), 0);

  return (
    <section className="flex flex-col gap-2" data-testid="rewind-files-section">
      <div className="flex items-center gap-1.5">
        <Eyebrow className="text-subtle">
          {m.session_dialogs_files_to_restore({}, { locale })}
        </Eyebrow>
        <HelpTip label={m.session_dialogs_about_restored_files({}, { locale })} side="top">
          {m.session_dialogs_ignored_files_such_as_env_node_modules_and({}, { locale })}
        </HelpTip>
        <div className="ms-auto flex items-center gap-2">
          <Pill className="tabular-nums" size="xs" tone="neutral">
            {preview.totalFilesToRestore.toLocaleString(locale)}{" "}
            {preview.totalFilesToRestore === 1
              ? m.session_dialogs_file({}, { locale })
              : m.session_dialogs_files({}, { locale })}
          </Pill>
          {totalInsertions > 0 || totalDeletions > 0 ? (
            <span className="flex items-center gap-1 font-mono text-transcript-caption tabular-nums">
              <span className="font-medium text-success">+{totalInsertions}</span>
              <span className="font-medium text-destructive">−{totalDeletions}</span>
            </span>
          ) : null}
        </div>
      </div>

      <div className="overflow-hidden rounded-md border border-line-soft bg-sunken/50">
        <ScrollArea
          className="overflow-hidden"
          viewportClassName={truncatedPending ? "max-h-36" : "max-h-52"}
        >
          <ul className="divide-y divide-line-soft" data-testid="rewind-files-list">
            {loadedFiles.map(file => (
              <RewindFileRow file={file} key={file.path} />
            ))}
          </ul>
        </ScrollArea>

        {truncatedPending ? (
          <div className="flex flex-wrap items-center justify-between gap-2 border-t border-line-soft bg-sunken px-3 py-2">
            <span className="text-eyebrow text-muted-foreground tabular-nums">
              {m.session_dialogs_showing({}, { locale })} {loadedCount.toLocaleString(locale)}{" "}
              {m.session_dialogs_of({}, { locale })}{" "}
              {preview.totalFilesToRestore.toLocaleString(locale)}{" "}
              {m.session_dialogs_files({}, { locale })}
            </span>
            <Button
              data-testid="rewind-load-remaining-files"
              disabled={loadingRemainingFiles}
              onClick={onLoadRemainingFiles}
              size="xs"
              type="button"
              variant="secondary"
            >
              {loadingRemainingFiles ? <Spinner aria-hidden="true" className="size-3" /> : null}
              {m.session_dialogs_load_remaining_files({}, { locale })}
              {loadedCount} {m.session_dialogs_of({}, { locale })} {preview.totalFilesToRestore})
            </Button>
          </div>
        ) : preview.filesTruncated && allFilesLoaded ? (
          <div className="flex items-center justify-between border-t border-line-soft bg-sunken px-3 py-2 text-eyebrow text-muted-foreground tabular-nums">
            <span>
              {m.session_dialogs_all({}, { locale })}{" "}
              {preview.totalFilesToRestore.toLocaleString(locale)}{" "}
              {m.session_dialogs_files_loaded({}, { locale })}
            </span>
            <span className="text-subtle">
              {m.session_dialogs_ready_to_restore({}, { locale })}
            </span>
          </div>
        ) : null}
      </div>
    </section>
  );
}

export function RewindLoadingBody() {
  const locale = useLocale();

  return (
    <SkeletonRegion
      className="flex flex-col gap-4"
      label={m.session_dialogs_loading_rewind_preview({}, { locale })}
    >
      <SkeletonText className="w-64 text-small-body" />

      <div className="flex flex-col gap-2">
        <Skeleton className="h-3 w-24" />
        <div className="grid grid-cols-2 gap-1 rounded-lg bg-sunken p-1">
          <Skeleton className="h-9 w-full rounded-md" />
          <Skeleton className="h-9 w-full rounded-md" />
        </div>
      </div>

      <div className="flex flex-col gap-2">
        <div className="flex items-center justify-between">
          <Skeleton className="h-3 w-28" />
          <Skeleton className="h-4 w-20 rounded-pill" />
        </div>
        <div className="overflow-hidden rounded-md border border-line-soft bg-sunken/50">
          <SkeletonRows
            className="divide-y divide-line-soft"
            count={4}
            rowClassName="flex-row items-center justify-between gap-3 px-3 py-3"
          >
            <Skeleton className="h-3.5 w-3/5" />
            <Skeleton className="h-3.5 w-16" />
          </SkeletonRows>
        </div>
      </div>
    </SkeletonRegion>
  );
}
