import * as m from "@compozy/i18n/messages/session_work";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuTrigger,
  Pill,
  Spinner,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  cn,
} from "@compozy/ui";
import { ChevronDown, ChevronRight, Copy, FileCode, Lock, MoreHorizontal } from "@compozy/ui/icons";

import type { DiffViewerFileHeaderState } from "@compozy/ui";

import { FileMenuItems, canOpenInTargets, type FilesRootRef } from "@/systems/files";

import type { SessionChangeNote } from "../../hooks/use-session-changes";
import { changeStatusLetter, type SessionChangeItem } from "../../lib/session-changes";
import { ChangesIconAction } from "./session-changes-states";

const STATUS_TONE: Record<string, string> = {
  A: "text-success",
  U: "text-muted-foreground",
  D: "text-destructive",
  C: "text-destructive",
};

/** A path as a muted directory and an emphasised basename. */
function SplitPath({ path }: { path: string }) {
  const slash = path.lastIndexOf("/");
  return (
    <>
      <span className="text-muted-foreground">{slash < 0 ? "" : path.slice(0, slash + 1)}</span>
      <span className="font-medium text-fg">{slash < 0 ? path : path.slice(slash + 1)}</span>
    </>
  );
}

type FileNoteReason =
  | "binary"
  | "gated"
  | SessionChangeNote
  | "error"
  | "too_large_to_expand"
  | "sensitive_context";

/**
 * Why a file shows no diff, or why its drawn diff can't expand context; `null` when the patch
 * renders as usual (or is still loading).
 */
function fileNote(
  item: SessionChangeItem,
  state: DiffViewerFileHeaderState,
  note: SessionChangeNote | undefined,
  revealed: boolean
): FileNoteReason | null {
  if (item.file.binary) return "binary";
  if (item.file.sensitive && !revealed) return "gated";
  if (state.status === "error") return "error";
  if (state.status === "unavailable") return note ?? null;
  if (state.status === "ready" && item.expandBlock) {
    return item.expandBlock === "too_large" ? "too_large_to_expand" : "sensitive_context";
  }
  return null;
}

export interface SessionChangeFileHeaderProps {
  item: SessionChangeItem;
  /** The session's files root: the file menu opens paths under it. */
  filesRoot: FilesRootRef;
  /** The first changed line, where Open in Files and the editors land. */
  firstLine: number | undefined;
  state: DiffViewerFileHeaderState;
  note: SessionChangeNote | undefined;
  revealed: boolean;
  selected: boolean;
  onToggleCollapsed: () => void;
  onOpenInViewer: () => void;
  onCopyPath: () => void;
  onReveal: () => void;
  onRetry: () => void;
}

/**
 * One diff's header (US-007.AC-4): status, path (directory muted, basename emphasised, a
 * rename as `old → new`), `+N −M`, collapse, Open in Files, Copy path, the shared file menu
 * in the desktop app — and the reason a file shows no diff: binary, sensitive, too large, or a
 * failed load.
 */
export function SessionChangeFileHeader({
  item,
  filesRoot,
  firstLine,
  state,
  note,
  revealed,
  selected,
  onToggleCollapsed,
  onOpenInViewer,
  onCopyPath,
  onReveal,
  onRetry,
}: SessionChangeFileHeaderProps) {
  const locale = useLocale();

  const letter = changeStatusLetter(item.file.status);
  const reason = fileNote(item, state, note, revealed);
  return (
    <div
      className={cn(
        "flex flex-col border-b border-line-soft bg-surface-1",
        selected && "bg-surface-2"
      )}
      data-testid="changes-file-header"
      data-path={item.path}
      data-selected={selected ? "true" : undefined}
    >
      <div className="flex h-8 min-w-0 items-center gap-1.5 px-2">
        <Button
          type="button"
          variant="quiet"
          size="icon-xs"
          aria-label={
            state.collapsed
              ? m.session_work_expand_label({ label: item.path }, { locale })
              : m.session_work_collapse_label({ label: item.path }, { locale })
          }
          aria-expanded={!state.collapsed}
          onClick={onToggleCollapsed}
        >
          {state.collapsed ? (
            <ChevronRight aria-hidden className="size-3.5" />
          ) : (
            <ChevronDown aria-hidden className="size-3.5" />
          )}
        </Button>
        <span
          className={cn(
            "w-3 shrink-0 text-center font-mono text-xs font-semibold",
            STATUS_TONE[letter] ?? "text-warning"
          )}
          title={item.file.status}
        >
          {letter}
        </span>
        <ChangeFilePath item={item} />
        <ChangeFileMarks item={item} />
        {state.status === "pending" && item.loadable !== false && !state.collapsed ? (
          <Spinner aria-label={m.session_work_loading_diff({}, { locale })} className="size-3" />
        ) : null}
        <ChangesIconAction
          label={m.session_work_open_in_files({}, { locale })}
          testId="changes-open-in-viewer"
          onClick={onOpenInViewer}
        >
          <FileCode aria-hidden className="size-3.5" />
        </ChangesIconAction>
        <ChangesIconAction
          label={m.session_work_copy_path({}, { locale })}
          testId="changes-copy-path"
          onClick={onCopyPath}
        >
          <Copy aria-hidden className="size-3.5" />
        </ChangesIconAction>
        {/* The file menu adds the editors and the reveal target, which only the desktop app can
            open; a deleted file has nothing on disk to open. */}
        {canOpenInTargets() && item.file.status !== "deleted" ? (
          <ChangeFileMenu
            root={filesRoot}
            path={item.path}
            line={firstLine}
            onOpenInViewer={onOpenInViewer}
          />
        ) : null}
      </div>
      {reason && !state.collapsed ? (
        <FileNote
          reason={reason}
          onReveal={onReveal}
          onRetry={onRetry}
          onOpenInViewer={onOpenInViewer}
        />
      ) : null}
    </div>
  );
}

/**
 * The changed path, a rename as `old → new`. A long path loses its start, not its end: siblings
 * that share a long prefix keep their nearest folders, file name and extension. `rtl` moves the
 * ellipsis to the start; the isolated `ltr` span keeps the path itself left-to-right.
 */
function ChangeFilePath({ item }: { item: SessionChangeItem }) {
  return (
    <p
      className="min-w-0 flex-1 truncate text-left font-mono text-xs [direction:rtl]"
      title={item.prevPath ? `${item.prevPath} → ${item.path}` : item.path}
    >
      <span dir="ltr">
        {item.prevPath ? (
          <>
            <SplitPath path={item.prevPath} />
            <span className="text-muted-foreground"> → </span>
          </>
        ) : null}
        <SplitPath path={item.path} />
      </span>
    </p>
  );
}

/** Generated and Sensitive marks, then the `+N −M` line counts. */
function ChangeFileMarks({ item }: { item: SessionChangeItem }) {
  const locale = useLocale();

  return (
    <>
      {item.file.generated ? (
        <Pill size="xs" tone="neutral">
          {m.session_work_generated({}, { locale })}
        </Pill>
      ) : null}
      {item.file.sensitive ? (
        <Lock
          aria-label={m.session_work_sensitive({}, { locale })}
          className="size-3 shrink-0 text-muted-foreground"
        />
      ) : null}
      <span className="flex shrink-0 items-center gap-1 font-mono text-xs tabular-nums">
        <span className="text-success">+{item.file.additions}</span>
        <span className="text-destructive">−{item.file.deletions}</span>
      </span>
    </>
  );
}

/** The shared file menu (Files tree row, viewer, folder header), led by Open in Files. */
function ChangeFileMenu({
  root,
  path,
  line,
  onOpenInViewer,
}: {
  root: FilesRootRef;
  path: string;
  line: number | undefined;
  onOpenInViewer: () => void;
}) {
  const locale = useLocale();

  return (
    <DropdownMenu>
      <Tooltip>
        <TooltipTrigger
          render={
            <DropdownMenuTrigger
              render={
                <Button
                  type="button"
                  variant="quiet"
                  size="icon-xs"
                  aria-label={m.session_work_more_actions_for_path({ path }, { locale })}
                  data-testid="changes-file-menu"
                />
              }
            />
          }
        >
          <MoreHorizontal aria-hidden className="size-3.5" />
        </TooltipTrigger>
        <TooltipContent>{m.session_work_more_actions({}, { locale })}</TooltipContent>
      </Tooltip>
      <DropdownMenuContent align="end" className="w-auto">
        <FileMenuItems
          host="dropdown"
          root={root}
          request={{ path, line }}
          copyPath={path}
          leading={[
            {
              kind: "item",
              id: "open-in-files",
              label: m.session_work_open_in_files({}, { locale }),
              icon: FileCode,
              onSelect: onOpenInViewer,
            },
          ]}
        />
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function noteAction(label: string, onClick: () => void) {
  return (
    <Button type="button" variant="outline" size="xs" onClick={onClick}>
      {label}
    </Button>
  );
}

function FileNote({
  reason,
  onReveal,
  onRetry,
  onOpenInViewer,
}: {
  reason: FileNoteReason;
  onReveal: () => void;
  onRetry: () => void;
  onOpenInViewer: () => void;
}) {
  const locale = useLocale();

  const body = {
    binary: { text: m.session_work_binary_file_changed({}, { locale }), button: null },
    gated: {
      text: m.session_work_sensitive_file_contents_hidden({}, { locale }),
      button: noteAction(m.session_work_show_contents({}, { locale }), onReveal),
    },
    sensitive: {
      text: m.session_work_sensitive_file_contents_hidden({}, { locale }),
      button: noteAction(m.session_work_show_contents({}, { locale }), onReveal),
    },
    too_large: {
      text: m.session_work_diff_too_large_to_display({}, { locale }),
      button: noteAction(m.session_work_open_in_files({}, { locale }), onOpenInViewer),
    },
    no_content: { text: m.session_work_no_content_changes({}, { locale }), button: null },
    too_large_to_expand: {
      text: m.session_work_file_too_large_to_expand({}, { locale }),
      button: null,
    },
    sensitive_context: {
      text: m.session_work_sensitive_file_context_stays_hidden({}, { locale }),
      button: null,
    },
    error: {
      text: m.session_work_couldnt_load_this_diff({}, { locale }),
      button: noteAction(m.session_work_retry({}, { locale }), onRetry),
    },
  }[reason];
  return (
    <div
      className="flex flex-wrap items-center gap-x-2 gap-y-1 px-3 pb-2 pl-10 text-xs text-muted-foreground"
      data-testid="changes-file-note"
      data-reason={reason}
    >
      <span>{body.text}</span>
      {body.button}
    </div>
  );
}
