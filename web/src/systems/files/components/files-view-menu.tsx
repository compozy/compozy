import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@compozy/ui";
import { Eye, FileDiff, MoreHorizontal, RefreshCw } from "@compozy/ui/icons";

import type { ComputerId } from "@/lib/computer-scope";

import type { FilesRootRef } from "../adapters/files-api";
import { FilesIconButton } from "./files-icon-button";
import { FileMenuItems } from "./open-in-menu-items";

export interface FilesViewMenuProps {
  root: FilesRootRef;
  computerId?: ComputerId;
  showIgnored: boolean;
  onShowIgnoredChange: (next: boolean) => void;
  changedOnly: boolean;
  onChangedOnlyChange: (next: boolean) => void;
  onRefresh: () => void;
  /** Only while the head has no room for its own button, and a folder is expanded. */
  onCollapseAll?: () => void;
}

/**
 * The tree's "…" menu: what the tree shows, Refresh, and the shared file menu for the root folder
 * (US-006.AC-4). The root has no root-relative path, so it offers the folder's own path and name.
 * The icon takes the active colour while an option hides files, so a short tree explains itself.
 */
export function FilesViewMenu({
  root,
  computerId,
  showIgnored,
  onShowIgnoredChange,
  changedOnly,
  onChangedOnlyChange,
  onRefresh,
  onCollapseAll,
}: FilesViewMenuProps) {
  const locale = useLocale();

  const hidesFiles = changedOnly || !showIgnored;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <FilesIconButton
            label={m.files_view_options({}, { locale })}
            active={hidesFiles}
            aria-description={hidesFiles ? m.files_file_filters_active({}, { locale }) : undefined}
            data-active={hidesFiles || undefined}
            data-testid="files-view-menu"
          >
            <MoreHorizontal aria-hidden />
          </FilesIconButton>
        }
      />
      <DropdownMenuContent align="end" className="w-auto">
        <DropdownMenuCheckboxItem
          checked={showIgnored}
          onCheckedChange={onShowIgnoredChange}
          data-testid="files-show-ignored"
        >
          <Eye aria-hidden className="size-3 text-subtle" />
          {m.files_show_ignored({}, { locale })}
        </DropdownMenuCheckboxItem>
        <DropdownMenuCheckboxItem
          checked={changedOnly}
          onCheckedChange={onChangedOnlyChange}
          data-testid="files-changed-only"
        >
          <FileDiff aria-hidden className="size-3 text-subtle" />
          {m.files_show_changed_only({}, { locale })}
        </DropdownMenuCheckboxItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem onClick={onRefresh} data-testid="files-refresh">
          <RefreshCw aria-hidden className="size-3" />
          {m.files_refresh({}, { locale })}
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <FileMenuItems
          host="dropdown"
          root={root}
          computerId={computerId}
          request={{ path: "", directory: true }}
          onCollapseAll={onCollapseAll}
        />
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
