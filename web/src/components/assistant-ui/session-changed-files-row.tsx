import * as m from "@compozy/i18n/messages/web_chat";
import { useLocale } from "@compozy/i18n/react";
import { useId, type ReactNode } from "react";

import { TranscriptDisclosure, cn } from "@compozy/ui";
import { FileText } from "@compozy/ui/icons";

import { CHANGED_FILES_VISIBLE_CAP } from "./session-timeline-changed-files";
import type { ChangedFileEntry, SessionChangedFilesRow } from "./session-timeline.logic";

// Signal palette as information, never decoration: additions read `--success`,
// deletions `--color-destructive`. The +/− sign carries the meaning too, so the stat never
// depends on color alone.
function DiffStat({
  additions,
  deletions,
  id,
  className,
}: {
  additions: number;
  deletions: number;
  id?: string;
  className?: string;
}) {
  return (
    <span
      id={id}
      data-slot="changed-files-diffstat"
      className={cn(
        "max-w-1/2 shrink-0 font-mono text-transcript-caption leading-normal tabular-nums",
        className
      )}
    >
      <bdi dir="ltr" className="flex flex-wrap items-center justify-end gap-x-1.5">
        <span className="font-medium text-success">+{additions}</span>
        <span className="font-medium text-destructive">−{deletions}</span>
      </bdi>
    </span>
  );
}

function splitPath(path: string): { dir: string; name: string } {
  const index = path.lastIndexOf("/");
  if (index < 0) return { dir: "", name: path };
  return { dir: path.slice(0, index + 1), name: path.slice(index + 1) };
}

// Soft breaks preserve the original path when it is copied. Only an unbroken
// segment wider than the line needs the CSS overflow fallback.
function pathWithBreaks(text: string) {
  const parts: ReactNode[] = [];
  let start = 0;
  for (const match of text.matchAll(/[/\\._-]/g)) {
    const end = match.index + 1;
    parts.push(text.slice(start, end), <wbr key={end} />);
    start = end;
  }
  parts.push(text.slice(start));
  return parts;
}

const ROW_CLASS = "flex min-h-transcript-row min-w-0 items-start gap-1.5 px-1.5 py-1";

function ChangedFileRow({
  file,
  onOpen,
}: {
  file: ChangedFileEntry;
  /** Opens Changes at this file (US-005.AC-6); absent for a session without a file root. */
  onOpen?: (path: string) => void;
}) {
  const locale = useLocale();

  const { dir, name } = splitPath(file.path);
  const statId = useId();
  const body = (
    <>
      <FileText aria-hidden="true" className="mt-0.5 size-3 shrink-0 text-faint" />
      <span className="min-w-0 flex-1 font-mono text-transcript-caption leading-normal whitespace-pre-wrap wrap-anywhere">
        {/* Let continuation lines reclaim the width below the counts. */}
        <DiffStat
          className="float-end ms-2"
          id={statId}
          additions={file.additions}
          deletions={file.deletions}
        />
        <bdi dir="ltr">
          {dir ? <span className="text-subtle">{pathWithBreaks(dir)}</span> : null}
          <span className="text-fg">{pathWithBreaks(name)}</span>
        </bdi>
      </span>
    </>
  );
  if (!onOpen) {
    return (
      <div data-testid="changed-file-row" className={ROW_CLASS}>
        {body}
      </div>
    );
  }
  return (
    <button
      type="button"
      data-testid="changed-file-row"
      aria-label={
        dir
          ? m.web_chat_review_changes_in_name_dir({ name, dir }, { locale })
          : m.web_chat_review_changes_in_name({ name }, { locale })
      }
      aria-describedby={statId}
      className={cn(
        ROW_CLASS,
        "w-full cursor-pointer rounded-sm text-start outline-none hover:bg-surface-2 focus-visible:shadow-focus-ring pointer-coarse:min-h-11 pointer-coarse:py-3"
      )}
      onClick={() => onOpen(file.path)}
    >
      {body}
    </button>
  );
}

/**
 * The settled-turn changed-files outcome, calm-transcript grammar: one
 * "Edited N files +A −D" line that expands to bare mono file lines behind the
 * detail rail — no card, no fill. A file opens the session's Changes at it
 * (no checkpoint/Undo semantics), capped at 8 files with a bare "+N more" tail.
 */
export function SessionChangedFilesRowView({
  row,
  onToggle,
  onOpenFile,
}: {
  row: SessionChangedFilesRow;
  onToggle: () => void;
  /** Opens the session's Changes at a file; absent where there is no file root. */
  onOpenFile?: (path: string) => void;
}) {
  const locale = useLocale();

  const fileCount = row.files.length;
  const visibleFiles = row.files.slice(0, CHANGED_FILES_VISIBLE_CAP);
  const hiddenCount = fileCount - visibleFiles.length;
  const detailsId = useId();
  return (
    <div data-testid="changed-files-row" data-expanded={String(row.expanded)} className="min-w-0">
      <TranscriptDisclosure
        className="max-w-full flex-wrap gap-y-0.5 pointer-coarse:min-h-11"
        expanded={row.expanded}
        onToggle={onToggle}
        aria-controls={detailsId}
        icon={<FileText aria-hidden="true" className="size-3 shrink-0 text-subtle" />}
        label={
          <>
            {(fileCount === 1 ? m.web_chat_edit_one : m.web_chat_edit_many)(
              { count: fileCount.toLocaleString(locale) },
              { locale }
            )}
          </>
        }
        trailing={<DiffStat additions={row.additions} deletions={row.deletions} />}
      />
      <div
        id={detailsId}
        data-testid="changed-files-list"
        hidden={!row.expanded}
        aria-hidden={!row.expanded}
        inert={!row.expanded}
        className={
          row.expanded
            ? "mt-0.5 mb-0.5 ms-transcript-detail-indent flex flex-col gap-px border-s border-line ps-transcript-detail-gutter"
            : undefined
        }
      >
        {row.expanded ? (
          <>
            {visibleFiles.map(file => (
              <ChangedFileRow
                key={file.path}
                file={file}
                {...(onOpenFile ? { onOpen: onOpenFile } : {})}
              />
            ))}
            {hiddenCount > 0 ? (
              <span className="min-h-transcript-row content-center text-transcript-meta text-subtle">
                +{hiddenCount}
                {m.web_chat_more({}, { locale })}
              </span>
            ) : null}
          </>
        ) : null}
      </div>
    </div>
  );
}
