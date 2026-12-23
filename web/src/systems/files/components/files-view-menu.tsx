import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuTrigger,
  type MenuTreeNode,
} from "@compozy/ui";
import { ChevronsDownUp, Eye, FileDiff, MoreHorizontal, RefreshCw } from "@compozy/ui/icons";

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

/** What the tree shows and how it reads: one group, ahead of the shared file menu. */
function viewNodes(
  {
    showIgnored,
    onShowIgnoredChange,
    changedOnly,
    onChangedOnlyChange,
    onRefresh,
    onCollapseAll,
  }: FilesViewMenuProps,
  locale: Locale
): MenuTreeNode[] {
  const nodes: MenuTreeNode[] = [
    {
      kind: "item",
      id: "show-ignored",
      label: m.files_show_ignored({}, { locale }),
      icon: Eye,
      toggled: showIgnored,
      closeOnClick: false,
      testId: "files-show-ignored",
      onSelect: () => onShowIgnoredChange(!showIgnored),
    },
    {
      kind: "item",
      id: "changed-only",
      label: m.files_show_changed_only({}, { locale }),
      icon: FileDiff,
      toggled: changedOnly,
      closeOnClick: false,
      testId: "files-changed-only",
      onSelect: () => onChangedOnlyChange(!changedOnly),
    },
    {
      kind: "item",
      id: "refresh",
      label: m.files_refresh({}, { locale }),
      icon: RefreshCw,
      testId: "files-refresh",
      onSelect: onRefresh,
    },
  ];
  if (onCollapseAll) {
    nodes.push({
      kind: "item",
      id: "collapse-all",
      label: m.files_collapse_all({}, { locale }),
      icon: ChevronsDownUp,
      onSelect: onCollapseAll,
    });
  }
  nodes.push({ kind: "separator", id: "after-view" });
  return nodes;
}

/**
 * The tree's "…" menu: what the tree shows, Refresh, and the shared file menu for the root folder
 * (US-006.AC-4). The root has no root-relative path, so it offers the folder's own path and name.
 * The icon takes the active colour while an option hides files, so a short tree explains itself.
 */
export function FilesViewMenu(props: FilesViewMenuProps) {
  const { root, computerId, showIgnored, changedOnly } = props;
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
        <FileMenuItems
          host="dropdown"
          root={root}
          computerId={computerId}
          request={{ path: "", directory: true }}
          leading={viewNodes(props, locale)}
        />
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
