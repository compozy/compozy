import type { FileTreeRowMenuItem } from "@compozy/ui";

import type { FilesRootRef } from "../adapters/files-api";
import { copyPathShortcuts } from "../lib/files-shortcuts";
import { FileMenuItems } from "./open-in-menu-items";

export interface FilesTreeRowMenuProps {
  root: FilesRootRef;
  item: FileTreeRowMenuItem;
  onOpenFile?: (path: string) => void;
  /** Absent where the surface has no file tabs. */
  onOpenInNewTab?: (path: string) => void;
  /** Absent for a folder that is not expanded: there is nothing to collapse. */
  onCollapseFolder?: (directory: string) => void;
  onSearchInFolder?: (path: string) => void;
}

/**
 * A tree row's context menu (`_uiux.md` S3): the shared file menu. Directories open without a
 * line (US-006.AC-4).
 */
export function FilesTreeRowMenu({
  root,
  item,
  onOpenFile,
  onOpenInNewTab,
  onCollapseFolder,
  onSearchInFolder,
}: FilesTreeRowMenuProps) {
  const directory = item.kind === "directory";
  const path = item.path.replace(/\/$/, "");
  return (
    <FileMenuItems
      host="dropdown"
      root={root}
      request={{ path: item.path, directory }}
      shortcuts={copyPathShortcuts()}
      onOpen={!directory && onOpenFile ? () => onOpenFile(path) : undefined}
      onOpenInNewTab={!directory && onOpenInNewTab ? () => onOpenInNewTab(path) : undefined}
      onCollapseFolder={
        directory && onCollapseFolder ? () => onCollapseFolder(item.path) : undefined
      }
      onSearchInFolder={directory && onSearchInFolder ? () => onSearchInFolder(path) : undefined}
    />
  );
}
