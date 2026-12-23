import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";
import { useRef } from "react";

import {
  Button,
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuShortcut,
  DropdownMenuTrigger,
} from "@compozy/ui";
import {
  Code2,
  Columns2,
  Ellipsis,
  Eye,
  FolderTree,
  Hash,
  RefreshCw,
  WrapText,
} from "@compozy/ui/icons";

import type { FilesRootRef } from "../adapters/files-api";
import { FILE_VIEWER_MODES, fileViewerModeLabel, isFileViewerMode } from "../lib/file-viewer-modes";
import {
  copyPathShortcuts,
  goToLineShortcutLabel,
  wrapShortcutLabel,
} from "../lib/files-shortcuts";
import type { FileViewerControls } from "./file-viewer-header";
import { FileMenuItems } from "./open-in-menu-items";

/** Every row has an icon, so the labels stay in one column. */
const MODE_ICONS = { source: Code2, preview: Eye, split: Columns2 } as const;

export interface FileViewerActionsMenuProps {
  root: FilesRootRef;
  path: string;
  controls: FileViewerControls;
  refreshing: boolean;
  onRefresh: () => void;
  onRevealInTree?: () => void;
}

/** Every action of the viewer in one "…" menu, then the shared file menu; the narrow header's only one. */
export function FileViewerActionsMenu({
  root,
  path,
  controls,
  refreshing,
  onRefresh,
  onRevealInTree,
}: FileViewerActionsMenuProps) {
  const locale = useLocale();
  const { mode, onModeChange, wrap, onWrapChange, onGoToLine, line } = controls;
  // Go to line opens an input that takes focus, so closing the menu must not take it back.
  const goingToLine = useRef(false);
  return (
    <DropdownMenu
      onOpenChange={open => {
        if (open) goingToLine.current = false;
      }}
    >
      <DropdownMenuTrigger
        render={
          <Button
            type="button"
            variant="quiet"
            size="icon-sm"
            aria-label={m.files_more_actions({}, { locale })}
            aria-busy={refreshing || undefined}
            data-testid="file-viewer-more"
          />
        }
      >
        <Ellipsis aria-hidden />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-auto" finalFocus={() => !goingToLine.current}>
        {mode && onModeChange ? (
          <>
            <DropdownMenuRadioGroup
              aria-label={m.files_view({}, { locale })}
              value={mode}
              onValueChange={(next: unknown) => {
                if (isFileViewerMode(next)) onModeChange(next);
              }}
            >
              {FILE_VIEWER_MODES.map(value => {
                const ModeIcon = MODE_ICONS[value];
                return (
                  <DropdownMenuRadioItem key={value} value={value} closeOnClick>
                    <ModeIcon aria-hidden className="size-3 text-subtle" />
                    {fileViewerModeLabel(value, locale)}
                  </DropdownMenuRadioItem>
                );
              })}
            </DropdownMenuRadioGroup>
            <DropdownMenuSeparator />
          </>
        ) : null}
        {onWrapChange ? (
          <DropdownMenuCheckboxItem
            checked={wrap ?? false}
            onCheckedChange={onWrapChange}
            closeOnClick
          >
            <WrapText aria-hidden className="size-3 text-subtle" />
            {m.files_word_wrap({}, { locale })}
            <DropdownMenuShortcut>{wrapShortcutLabel()}</DropdownMenuShortcut>
          </DropdownMenuCheckboxItem>
        ) : null}
        {onGoToLine ? (
          <DropdownMenuItem
            onClick={() => {
              goingToLine.current = true;
              onGoToLine();
            }}
            data-testid="file-viewer-go-to-line"
          >
            <Hash aria-hidden className="size-3" />
            {m.files_go_to_line_2({}, { locale })}
            <DropdownMenuShortcut>{goToLineShortcutLabel()}</DropdownMenuShortcut>
          </DropdownMenuItem>
        ) : null}
        {onRevealInTree ? (
          <DropdownMenuItem onClick={onRevealInTree} data-testid="file-viewer-reveal">
            <FolderTree aria-hidden className="size-3" />
            {m.files_reveal_in_tree({}, { locale })}
          </DropdownMenuItem>
        ) : null}
        <DropdownMenuItem disabled={refreshing} onClick={onRefresh}>
          <RefreshCw aria-hidden className="size-3" />
          {m.files_refresh({}, { locale })}
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <FileMenuItems
          host="dropdown"
          root={root}
          request={{ path, line }}
          selectedLine={line}
          shortcuts={copyPathShortcuts()}
        />
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
