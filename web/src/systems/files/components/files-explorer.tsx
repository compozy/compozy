import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  FileTree,
  ResizableHandle,
  ResizablePanel,
  ResizablePanelGroup,
  SearchInput,
  SkeletonRows,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";
import { Eye, GitBranch, RefreshCw } from "@compozy/ui/icons";

import type { FilesRootRef } from "../adapters/files-api";
import type { FileTreeBridge } from "../hooks/use-file-tree-bridge";
import { useFilesExplorer } from "../hooks/use-files-explorer";
import type { FileViewerTarget, ViewerFindSeed } from "../lib/file-viewer-target";
import { ExplorerPaneSwitch } from "./explorer-pane-switch";
import { FilesSearchPane } from "./files-search-pane";
import { GoToFileBox } from "./go-to-file-box";
import { FileTreeUnavailableState, FileViewerMessageState } from "./file-viewer-states";
import { FileTreeNotes } from "./file-tree-notes";
import { FileViewerPane } from "./file-viewer-pane";
import { FilesTreeRowMenu } from "./files-tree-row-menu";
import { OpenRootInMenu } from "./open-in-button";

export interface FilesExplorerProps {
  root: FilesRootRef;
  /** What the viewer shows; a file target is also the tree's selection. */
  target: FileViewerTarget | null;
  /**
   * The operator opened a file: from the tree, Go to file (`line` from `name:42`), or a
   * Search match (`line` plus the Find in file seed).
   */
  onOpenFile: (path: string, line?: number, find?: ViewerFindSeed) => void;
  /** The way out of a root that is gone (the Files app's "Switch to project root"). */
  unavailableAction?: React.ReactNode;
}

function TreeIconAction({
  label,
  pressed,
  onClick,
  children,
  testId,
}: {
  label: string;
  pressed?: boolean;
  onClick: () => void;
  children: React.ReactNode;
  testId: string;
}) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            type="button"
            variant="quiet"
            size="icon-xs"
            aria-label={label}
            aria-pressed={pressed}
            data-testid={testId}
            onClick={onClick}
          />
        }
      >
        {children}
      </TooltipTrigger>
      <TooltipContent>{label}</TooltipContent>
    </Tooltip>
  );
}

function TreeHeader({
  root: rootRef,
  bridge,
  filter,
  onFilterChange,
  showIgnored,
  onShowIgnoredChange,
}: {
  root: FilesRootRef;
  bridge: FileTreeBridge;
  filter: string;
  onFilterChange: (next: string) => void;
  showIgnored: boolean;
  onShowIgnoredChange: (next: boolean) => void;
}) {
  const locale = useLocale();

  const root = bridge.root.status === "ready" ? bridge.root.root : null;
  return (
    <div className="@container/file-tree-head flex shrink-0 flex-col gap-1.5 border-b border-line-soft px-2 py-2">
      <div className="flex min-w-0 flex-wrap items-center gap-x-1.5 gap-y-1">
        <p
          className="flex min-w-0 flex-1 flex-col gap-0.5 text-xs font-medium text-fg @max-[14rem]/file-tree-head:basis-full"
          data-testid="files-root-name"
        >
          <span dir="auto" className="truncate" title={root?.name}>
            {root?.name ?? ""}
          </span>
          {root?.branch ? (
            <span className="inline-flex min-w-0 items-center gap-1 font-normal text-muted-foreground">
              <GitBranch aria-hidden className="size-3 shrink-0" />
              <span dir="ltr" className="truncate" title={root.branch}>
                {root.branch}
              </span>
            </span>
          ) : null}
        </p>
        <TreeIconAction
          label={m.files_show_ignored({}, { locale })}
          testId="files-show-ignored"
          pressed={showIgnored}
          onClick={() => onShowIgnoredChange(!showIgnored)}
        >
          <Eye aria-hidden className="size-3.5" />
        </TreeIconAction>
        <TreeIconAction
          label={m.files_refresh({}, { locale })}
          testId="files-refresh"
          onClick={bridge.refresh}
        >
          <RefreshCw aria-hidden className="size-3.5" />
        </TreeIconAction>
        {root ? <OpenRootInMenu root={rootRef} /> : null}
      </div>
      <SearchInput
        dir="auto"
        aria-label={m.files_filter_files_2({}, { locale })}
        placeholder={m.files_filter_files({}, { locale })}
        value={filter}
        onChange={onFilterChange}
        data-testid="files-filter"
      />
    </div>
  );
}

function TreeBody({
  root,
  bridge,
  filter,
  selectedPath,
  revealKey,
  onOpenFile,
  resetKey,
}: {
  root: FilesRootRef;
  bridge: FileTreeBridge;
  filter: string;
  selectedPath: string | null;
  revealKey: string;
  onOpenFile: (path: string) => void;
  resetKey: string;
}) {
  const locale = useLocale();

  switch (bridge.root.status) {
    case "loading":
      return (
        <div className="p-2" data-testid="files-tree-loading" aria-busy>
          <SkeletonRows count={8} />
        </div>
      );
    case "unavailable":
      return <FileTreeUnavailableState />;
    case "error":
      return (
        <FileViewerMessageState
          testId="files-tree-error"
          title={m.files_couldnt_list_files({}, { locale })}
          description={bridge.root.message}
          onRetry={bridge.root.retry}
        />
      );
    case "ready":
      return (
        <>
          <FileTree
            aria-label={m.files_project_files({}, { locale })}
            className="min-h-0 flex-1"
            data-testid="files-tree"
            surface="sunken"
            paths={bridge.paths}
            loadingPaths={bridge.loadingPaths}
            decorations={bridge.decorations}
            selectedPath={selectedPath}
            revealKey={revealKey}
            onSelect={onOpenFile}
            onExpand={bridge.expand}
            onExpandedChange={bridge.expandedChanged}
            filter={filter}
            filterEmpty={
              <p className="px-3 py-2 text-xs text-muted-foreground">
                {m.files_no_loaded_files_match({}, { locale })}
              </p>
            }
            empty={
              <p className="px-3 py-2 text-xs text-muted-foreground">
                {m.files_this_folder_is_empty({}, { locale })}
              </p>
            }
            resetKey={resetKey}
            rowMenu={item => <FilesTreeRowMenu root={root} item={item} />}
          />
          <FileTreeNotes bridge={bridge} />
        </>
      );
  }
}

/**
 * The project files explorer (`_uiux.md` S3): a lazy tree on the left and the viewer on the
 * right, over a project checkout or worktree root (the Files app).
 */
export function FilesExplorer({ root, target, onOpenFile, unavailableAction }: FilesExplorerProps) {
  const locale = useLocale();

  const explorer = useFilesExplorer(root, target);
  const { bridge, pane } = explorer;
  if (bridge.root.status === "unavailable") {
    return <FileTreeUnavailableState action={unavailableAction} />;
  }
  return (
    <div className="relative flex min-h-0 flex-1 flex-col" onKeyDown={explorer.onKeyDown}>
      <ResizablePanelGroup
        orientation="horizontal"
        className="min-h-0 flex-1"
        data-testid="files-explorer"
      >
        <ResizablePanel
          defaultSize={280}
          minSize={180}
          maxSize="60%"
          style={{ overflow: "hidden" }}
        >
          <div className="flex h-full min-h-0 flex-col bg-sunken">
            <ExplorerPaneSwitch
              pane={pane}
              onPaneChange={explorer.setPane}
              onGoToFile={explorer.openGoToFile}
              primaryKey={explorer.primaryKey}
            />
            {/* Both panes stay mounted, so switching keeps the tree and the last search. */}
            <div className={pane === "files" ? "flex min-h-0 flex-1 flex-col" : "hidden"}>
              <TreeHeader
                root={root}
                bridge={bridge}
                filter={explorer.filter}
                onFilterChange={explorer.setFilter}
                showIgnored={explorer.showIgnored}
                onShowIgnoredChange={explorer.setShowIgnored}
              />
              <TreeBody
                root={root}
                bridge={bridge}
                filter={explorer.filter}
                selectedPath={explorer.selectedPath}
                revealKey={explorer.revealKey}
                onOpenFile={path => onOpenFile(path)}
                resetKey={explorer.showIgnored ? "all" : "visible"}
              />
            </div>
            <div className={pane === "search" ? "flex min-h-0 flex-1 flex-col" : "hidden"}>
              <FilesSearchPane
                root={root}
                focusToken={explorer.searchFocus}
                onOpenMatch={onOpenFile}
              />
            </div>
          </div>
        </ResizablePanel>
        <ResizableHandle aria-label={m.files_resize_file_tree({}, { locale })} />
        <ResizablePanel minSize={240} style={{ overflow: "hidden" }}>
          <div className="flex h-full min-h-0 flex-col" data-testid="file-viewer">
            <FileViewerPane
              root={root}
              target={target}
              onRevealInTree={() => {
                explorer.setFilter("");
                explorer.showFiles();
                explorer.revealSelection();
              }}
              onRevealFolder={explorer.revealFolder}
              onRefreshTree={bridge.refresh}
              onOpenFile={path => onOpenFile(path)}
            />
          </div>
        </ResizablePanel>
      </ResizablePanelGroup>
      {explorer.goToFileOpen ? (
        <GoToFileBox
          root={root}
          recent={explorer.recent}
          onClose={explorer.closeGoToFile}
          onOpenFile={(path, line) => {
            explorer.showFiles();
            onOpenFile(path, line);
          }}
          onRevealFolder={explorer.revealFolder}
        />
      ) : null}
    </div>
  );
}
