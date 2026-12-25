import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";

import {
  ContextMenu,
  ContextMenuContent,
  ContextMenuTrigger,
  ToggleGroup,
  ToggleGroupItem,
} from "@compozy/ui";

import { formatFileSize } from "@/lib/format-file-size";
import { cn } from "@/lib/utils";

import type { FilesRootRef } from "../adapters/files-api";
import type { FileViewerMode } from "../lib/file-preview";
import { FILE_VIEWER_MODES, fileViewerModeLabel, isFileViewerMode } from "../lib/file-viewer-modes";
import { copyPathShortcuts } from "../lib/files-shortcuts";
import { FileViewerActionsMenu } from "./file-viewer-actions-menu";
import { FileViewerPath } from "./file-viewer-path";
import { FileMenuItems } from "./open-in-menu-items";

/** What the open view lets the header control; an absent control is not offered. */
export interface FileViewerControls {
  /** The view mode, for files with a rendered form. */
  mode?: FileViewerMode;
  onModeChange?: (mode: FileViewerMode) => void;
  /** Word wrap, while the source is on screen. */
  wrap?: boolean;
  onWrapChange?: (wrap: boolean) => void;
  onGoToLine?: () => void;
  /** The line on show, which Open in passes to the editor. */
  line?: number;
}

/** Source / Preview / Split, for files with a rendered form (Cmd/Ctrl+Shift+V flips the first two). */
function FileViewerModeToggle({
  mode,
  onModeChange,
}: {
  mode: FileViewerMode;
  onModeChange: (mode: FileViewerMode) => void;
}) {
  const locale = useLocale();

  return (
    <ToggleGroup
      size="sm"
      aria-label={m.files_view({}, { locale })}
      value={[mode]}
      onValueChange={value => {
        const next = value[0];
        if (isFileViewerMode(next)) onModeChange(next);
      }}
      data-testid="file-viewer-mode"
    >
      {FILE_VIEWER_MODES.map(value => (
        <ToggleGroupItem
          key={value}
          value={value}
          className="aria-pressed:bg-selected"
          data-testid={`file-viewer-mode-${value}`}
        >
          {fileViewerModeLabel(value, locale)}
        </ToggleGroupItem>
      ))}
    </ToggleGroup>
  );
}

export interface FileViewerHeaderProps {
  root: FilesRootRef;
  path: string;
  size?: number;
  refreshing?: boolean;
  /** The Back and Forward buttons, ahead of the path; absent where there is no history. */
  history?: ReactNode;
  onCopyPath: () => void;
  onRevealFolder?: (path: string) => void;
  onRevealInTree?: () => void;
  onRefresh: () => void;
  /** The Open in slot (desktop only); absent elsewhere. */
  openIn?: ReactNode;
  controls: FileViewerControls;
}

/**
 * One row that never wraps: where the file is at the start, what to do with it at the end. Only
 * the mode and Open in stand on their own; "…" holds every action, and under a narrow width it
 * holds those two as well.
 */
export function FileViewerHeader({
  root,
  path,
  size,
  refreshing = false,
  history,
  onCopyPath,
  onRevealFolder,
  onRevealInTree,
  onRefresh,
  openIn,
  controls,
}: FileViewerHeaderProps) {
  const locale = useLocale();
  const { mode, onModeChange, line } = controls;
  return (
    <div
      data-testid="file-viewer-header"
      className="@container/head min-w-0 shrink-0 border-b border-line-soft"
    >
      <div className="flex min-h-9 min-w-0 items-center gap-2 px-2 py-1">
        {history ? <div className="flex shrink-0 items-center gap-0.5">{history}</div> : null}
        {/* A folder name has its own padding, so the space after the history looks the same. */}
        <div className={cn("flex min-w-0 flex-1 items-baseline gap-2", history && "-ms-1")}>
          <ContextMenu>
            <ContextMenuTrigger className="min-w-0">
              <FileViewerPath path={path} onCopyPath={onCopyPath} onRevealFolder={onRevealFolder} />
            </ContextMenuTrigger>
            <ContextMenuContent>
              <FileMenuItems
                host="context"
                root={root}
                request={{ path, line }}
                selectedLine={line}
                shortcuts={copyPathShortcuts()}
              />
            </ContextMenuContent>
          </ContextMenu>
          {size !== undefined ? (
            <span
              dir="ltr"
              className="hidden shrink-0 text-xs text-subtle tabular-nums @xs/head:inline"
            >
              {formatFileSize(size, locale)}
            </span>
          ) : null}
        </div>
        {mode && onModeChange ? (
          <div className="hidden shrink-0 @md/head:flex">
            <FileViewerModeToggle mode={mode} onModeChange={onModeChange} />
          </div>
        ) : null}
        {openIn ? <div className="hidden shrink-0 @xl/head:not-empty:flex">{openIn}</div> : null}
        <FileViewerActionsMenu
          root={root}
          path={path}
          controls={controls}
          refreshing={refreshing}
          onRefresh={onRefresh}
          onRevealInTree={onRevealInTree}
        />
      </div>
    </div>
  );
}
