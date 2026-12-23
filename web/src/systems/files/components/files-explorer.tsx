import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";
import { FileTree, ResizableHandle, ResizablePanel, ResizablePanelGroup } from "@compozy/ui";

import type { FilesRootRef } from "../adapters/files-api";
import { useFilesExplorer, type FilesExplorerModel } from "../hooks/use-files-explorer";
import type { FilesTreeView } from "../hooks/use-files-tree-view";
import { treeRowReference, writeFileReferenceDrag } from "../lib/file-reference-drag";
import type { FileViewerTarget, ViewerFindSeed } from "../lib/file-viewer-target";
import { folderGlob } from "../lib/search-globs";
import { ExplorerHead } from "./explorer-head";
import { FilesSearchPane } from "./files-search-pane";
import { GoToFileBox } from "./go-to-file-box";
import { FileTreeUnavailableState, FileViewerMessageState } from "./file-viewer-states";
import { FileTreeNotes } from "./file-tree-notes";
import { FileViewerPane } from "./file-viewer-pane";
import { FilesStartView } from "./files-start-view";
import { FilesTreeRowMenu } from "./files-tree-row-menu";
import { FilesTreeSkeleton } from "./files-tree-skeleton";
import { FilesViewerPanel, type FilesViewerTabs } from "./files-viewer-panel";

export interface FilesExplorerProps {
  root: FilesRootRef;
  /** What the viewer shows; a file target is also the tree's selection. */
  target: FileViewerTarget | null;
  /**
   * The operator opened a file: from the tree, Go to file (`line` from `name:42`), or a
   * Search match (`line` plus the Find in file seed).
   */
  onOpenFile: (path: string, line?: number, find?: ViewerFindSeed) => void;
  /** The open file tabs. Without them a click only changes the target. */
  tabs?: FilesViewerTabs;
  /** The Back and Forward buttons, which lead the viewer's header. */
  history?: React.ReactNode;
  /** The way out of a root that is gone (the Files app's "Switch to project root"). */
  unavailableAction?: React.ReactNode;
}

function TreeMessage({ children }: { children: React.ReactNode }) {
  return <p className="px-3.5 py-1.5 text-xs text-muted-foreground">{children}</p>;
}

/** What an unmatched filter knows: the other folders answer after the listed ones. */
function filterEmptyText(view: FilesTreeView, locale: Locale): string {
  if (view.search === "searching") return m.files_searching_other_folders({}, { locale });
  if (view.search === "done") return m.files_no_files_match({}, { locale });
  return m.files_no_loaded_files_match({}, { locale });
}

function TreeBody({
  root,
  explorer,
  onActivateFile,
  onOpenFile,
  onOpenInNewTab,
}: {
  root: FilesRootRef;
  explorer: FilesExplorerModel;
  /** A click or Enter on a file row, with its click count. */
  onActivateFile: (path: string, clicks: number) => void;
  onOpenFile: (path: string) => void;
  onOpenInNewTab?: (path: string) => void;
}) {
  const locale = useLocale();

  const { bridge, view } = explorer;
  switch (bridge.root.status) {
    case "loading":
      return (
        <div className="px-2" data-testid="files-tree-loading" aria-busy>
          <FilesTreeSkeleton />
        </div>
      );
    case "unavailable":
      return <FileTreeUnavailableState compact />;
    case "error":
      return (
        <FileViewerMessageState
          compact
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
            treeRef={explorer.treeRef}
            aria-label={m.files_project_files({}, { locale })}
            className="min-h-0 flex-1"
            data-testid="files-tree"
            surface="sunken"
            paths={view.paths}
            initialExpandedPaths={bridge.expanded}
            loadingPaths={bridge.loadingPaths}
            decorations={view.decorations}
            selectedPath={explorer.selectedPath}
            revealKey={explorer.revealKey}
            onSelect={onActivateFile}
            onExpand={bridge.expand}
            onExpandedChange={explorer.expandedChanged}
            filter={explorer.filter}
            filterEmpty={<TreeMessage>{filterEmptyText(view, locale)}</TreeMessage>}
            empty={
              <TreeMessage>
                {explorer.changedOnly
                  ? m.files_no_changed_files({}, { locale })
                  : m.files_this_folder_is_empty({}, { locale })}
              </TreeMessage>
            }
            resetKey={explorer.showIgnored ? "all" : "visible"}
            onRowDragStart={(path, transfer) =>
              writeFileReferenceDrag(transfer, treeRowReference(root, path))
            }
            rowMenu={item => (
              <FilesTreeRowMenu
                root={root}
                item={item}
                onOpenFile={onOpenFile}
                onOpenInNewTab={onOpenInNewTab}
                onCollapseFolder={
                  bridge.expanded.includes(item.path) ? explorer.collapseFolder : undefined
                }
                onSearchInFolder={
                  folderGlob(item.path) === null ? undefined : explorer.searchInFolder
                }
              />
            )}
          />
          <FileTreeNotes bridge={bridge} view={view} />
        </>
      );
  }
}

/**
 * The project files explorer (`_uiux.md` S3): a lazy tree on the left and the viewer on the
 * right, over a project checkout or worktree root (the Files app).
 */
export function FilesExplorer({
  root,
  target,
  onOpenFile,
  tabs,
  history,
  unavailableAction,
}: FilesExplorerProps) {
  const locale = useLocale();

  const explorer = useFilesExplorer(root, target);
  const { bridge, pane } = explorer;
  // A double click, or Enter (a click with no count) on the open file, keeps its tab.
  const activateFile = (path: string, clicks: number) => {
    const open = target?.kind === "file" && target.path === path;
    if (tabs && open && clicks !== 1) tabs.onKeep(path);
    else onOpenFile(path);
  };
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
            <ExplorerHead root={root} explorer={explorer} />
            {/* Both panes stay mounted, so switching keeps the tree and the last search. */}
            <div className={pane === "files" ? "flex min-h-0 flex-1 flex-col" : "hidden"}>
              <TreeBody
                root={root}
                explorer={explorer}
                onActivateFile={activateFile}
                onOpenFile={path => onOpenFile(path)}
                onOpenInNewTab={tabs?.onOpenInNewTab}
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
          <FilesViewerPanel root={root} target={target} tabs={tabs}>
            {target === null || target.kind === "directory" ? (
              <FilesStartView
                root={root}
                recent={explorer.recent}
                showIgnored={explorer.showIgnored}
                primaryKey={explorer.primaryKey}
                onOpenFile={path => onOpenFile(path)}
                onGoToFile={explorer.openGoToFile}
              />
            ) : (
              <FileViewerPane
                root={root}
                target={target}
                history={history}
                onRevealInTree={explorer.revealSelection}
                onRevealFolder={explorer.revealFolder}
                onRefreshTree={bridge.refresh}
                onOpenFile={path => onOpenFile(path)}
              />
            )}
          </FilesViewerPanel>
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
