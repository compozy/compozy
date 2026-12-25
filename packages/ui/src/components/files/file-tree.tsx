"use client";

import * as m from "@compozy/i18n/messages/ui_content";
import { useLocale } from "@compozy/i18n/react";
import { FileTree as PierreFileTree } from "@pierre/trees/react";
import * as React from "react";

import { cn } from "../../lib/utils";
import type { FileTreeDecorations } from "./file-tree-model";
import { fileTreeRow, fileTreeRowPath } from "./file-tree-row";
import { FileTreeRowMenu } from "./file-tree-row-menu";
import { useFileTreeModel } from "./hooks/use-file-tree-model";

export type { FileTreeDecoration, FileTreeDecorations, FileTreeStatus } from "./file-tree-model";

export interface FileTreeRowMenuItem {
  kind: "directory" | "file";
  name: string;
  path: string;
}

export interface FileTreeRowMenuControls {
  close: () => void;
}

export interface FileTreeHandle {
  /** Collapses these directories (`dir/`), or every directory when none are named. */
  collapse: (directoryPaths?: readonly string[]) => void;
}

export interface FileTreeProps extends Omit<
  React.ComponentProps<"div">,
  "children" | "onSelect" | "aria-label"
> {
  /** Collapse control for a header button or a row menu. */
  treeRef?: React.Ref<FileTreeHandle>;
  /** Accessible name for the tree. */
  "aria-label": string;
  /**
   * Root-relative tree paths; directories end in `/`. Pass the loaded set as
   * it grows — the tree applies additions and removals incrementally.
   */
  paths: readonly string[];
  /** Directory expansion when paths first appear. Lazy explorers keep `closed`. */
  initialExpansion?: "closed" | "open";
  /**
   * Directories (`dir/`) to open when they arrive in `paths` under an open parent, such as an
   * expansion saved from the last visit. After that the user owns each directory's state.
   */
  initialExpandedPaths?: readonly string[];
  /**
   * Fires when a directory with no loaded children is expanded. Once its children load,
   * collapsing and re-expanding does not fire again until `resetKey` changes; a directory that
   * is still childless (its listing failed) fires again on its next expansion. While `filter` is
   * set, only a directory the user activates fires: the filter itself opens every match.
   */
  onExpand?: (directoryPath: string) => void;
  /**
   * Every expanded directory (`dir/`), reported whenever the set changes, including collapses.
   * A lazy explorer uses it to keep collapsed folders' listings idle.
   */
  onExpandedChange?: (directoryPaths: readonly string[]) => void;
  /** Directories whose children are being fetched; they show a spinner. */
  loadingPaths?: readonly string[];
  /**
   * Fires for every file activation, including re-clicking the selected row. `clicks` is 2 for the
   * second click of a double click, and 0 for the keyboard.
   */
  onSelect?: (path: string, clicks: number) => void;
  /**
   * Controlled selection. The tree selects it, expands its loaded ancestors
   * (which fires `onExpand` for unloaded ones), and scrolls it into view. A
   * directory (`dir/`) is expanded too. A file the user activates in the tree is only selected:
   * its row is already in view.
   */
  selectedPath?: string | null;
  /**
   * Reveals `selectedPath` again when it changes (a new open request or "Reveal in tree").
   * Without a change, a user's collapse of the selection's ancestors sticks.
   */
  revealKey?: string | number;
  decorations?: FileTreeDecorations;
  /** Hides rows that do not match; matching runs over loaded paths only. */
  filter?: string;
  /** Shown instead of the tree when `filter` matches nothing. */
  filterEmpty?: React.ReactNode;
  /** Shown instead of the tree when `paths` is empty. */
  empty?: React.ReactNode;
  /**
   * Row context menu items (`DropdownMenuItem`, `DropdownMenuSeparator`, …), opened by
   * right-click, Shift+F10, or the ContextMenu key. The tree renders them in a menu at the row;
   * return `null` for a row without a menu.
   */
  rowMenu?: (item: FileTreeRowMenuItem, controls: FileTreeRowMenuControls) => React.ReactNode;
  /**
   * Makes the rows draggable out of the tree; it puts the row's data on the drag. The tree itself
   * takes no drop, so a drag never moves a file.
   */
  onRowDragStart?: (path: string, dataTransfer: DataTransfer) => void;
  /** Changing it replaces the whole model (root switch or full refresh). */
  resetKey?: string | number;
  /**
   * The surface the tree sits on. The tree paints it, and its truncation marks need it to cover
   * clipped text, so match the panel behind the tree.
   */
  surface?: "canvas" | "sunken";
}

function FileTree({
  treeRef,
  "aria-label": ariaLabel,
  paths,
  initialExpansion = "closed",
  initialExpandedPaths,
  onExpand,
  onExpandedChange,
  loadingPaths,
  onSelect,
  selectedPath,
  revealKey,
  decorations,
  filter,
  filterEmpty,
  empty,
  rowMenu,
  onRowDragStart,
  resetKey,
  surface = "canvas",
  className,
  onMouseMove,
  onMouseLeave,
  ...props
}: FileTreeProps) {
  const locale = useLocale();
  const { collapse, filterMatches, handleClickCapture, handleHover, hoverTitle, model } =
    useFileTreeModel({
      decorations,
      filter,
      initialExpandedPaths,
      initialExpansion,
      loadingPaths,
      onExpand,
      onExpandedChange,
      onSelect,
      paths,
      resetKey,
      selectedPath,
      revealKey,
    });
  React.useImperativeHandle(treeRef, () => ({ collapse }), [collapse]);
  const isEmpty = paths.length === 0;
  // Pierre draws the complete tree when a filter matches nothing, and it sets an inline `display`.
  // An invisible tree keeps its measured size, takes no focus and leaves its place to the message.
  const isCovered = isEmpty || !filterMatches;

  return (
    <div
      data-slot="file-tree"
      data-surface={surface}
      className={cn("relative flex h-full min-h-0 flex-col", className)}
      onClickCapture={handleClickCapture}
      // Pierre's own drag support moves files inside the tree and stops while a filter is set, so
      // the pressed row becomes a plain native drag source instead.
      onMouseDownCapture={event => {
        const row = onRowDragStart ? fileTreeRow(event.nativeEvent) : null;
        if (row) row.draggable = true;
      }}
      onDragStart={event => {
        const path = fileTreeRowPath(event.nativeEvent);
        if (path) onRowDragStart?.(path, event.dataTransfer);
      }}
      onMouseMove={event => {
        handleHover(event);
        onMouseMove?.(event);
      }}
      onMouseLeave={event => {
        handleHover(event);
        onMouseLeave?.(event);
      }}
      title={hoverTitle}
      {...props}
    >
      <PierreFileTree
        model={model}
        aria-label={ariaLabel}
        className={cn("block min-h-0 flex-1", isCovered && "invisible")}
        renderContextMenu={
          rowMenu
            ? (item, context) => {
                const items = rowMenu(
                  { kind: item.kind, name: item.name, path: item.path },
                  { close: () => context.close() }
                );
                if (items === null || items === undefined) return null;
                return (
                  <FileTreeRowMenu
                    anchor={{ getBoundingClientRect: () => DOMRect.fromRect(context.anchorRect) }}
                    label={m.ui_content_actions_for({ name: item.name }, { locale })}
                    onClose={() => context.close()}
                  >
                    {items}
                  </FileTreeRowMenu>
                );
              }
            : undefined
        }
      />
      {isCovered ? (
        <div
          data-slot={isEmpty ? "file-tree-empty" : "file-tree-filter-empty"}
          className="absolute inset-x-0 top-0"
        >
          {isEmpty ? empty : filterEmpty}
        </div>
      ) : null}
    </div>
  );
}

export { FileTree };
